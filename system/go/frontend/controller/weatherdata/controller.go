package weatherdata

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"weather-station/frontend/gateway/database"

	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

// Controller retrieves weather data from the database gateway.
type Controller struct {
	log           *zap.Logger
	db            *database.Gateway
	defaultNodeID string
	readingMaxAge time.Duration
}

// ControllerParams defines dependencies for Controller.
type ControllerParams struct {
	fx.In

	Logger   *zap.Logger
	Database *database.Gateway
}

// New creates a new weatherdata Controller instance.
func New(params ControllerParams) (*Controller, error) {
	maxAge := defaultReadingMaxAge
	if raw := strings.TrimSpace(os.Getenv("READING_MAX_AGE")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			return nil, fmt.Errorf("invalid READING_MAX_AGE %q: must be a positive Go duration (e.g. 1h, 30m)", raw)
		}
		maxAge = parsed
	}
	return &Controller{
		log:           params.Logger,
		db:            params.Database,
		defaultNodeID: strings.TrimSpace(os.Getenv("DEFAULT_NODE_ID")),
		readingMaxAge: maxAge,
	}, nil
}

func formatIssueTime(ts *timestamppb.Timestamp) (string, string) {
	if ts == nil || ts.AsTime().IsZero() {
		return "", ""
	}
	utcIssue := ts.AsTime().UTC()
	return utcIssue.Format("2006-01-02 15:04 UTC"), utcIssue.Format(time.RFC3339)
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var grpcErr interface{ GRPCStatus() *status.Status }
	return errors.As(err, &grpcErr) && grpcErr.GRPCStatus().Code() == codes.DeadlineExceeded
}

func sectionErrorMessage(err error, timeoutMessage, unavailableMessage string) string {
	if isTimeoutError(err) {
		return timeoutMessage
	}
	return unavailableMessage
}

func buildRetryURL(nodeID string) string {
	if nodeID == "" {
		return "/"
	}
	return "/?node_id=" + url.QueryEscape(nodeID)
}

// GetDashboardData queries the database gateway and prepares weather data for the dashboard.
func (c *Controller) GetDashboardData(ctx context.Context, requestedNodeID string) DashboardData {
	now := time.Now().UTC()
	data := DashboardData{
		Title:    "Weather Station Dashboard",
		SunArc:   semicirclePath(100, 90, 90),
		RetryURL: buildRetryURL(requestedNodeID),
	}

	selectedNodeID := requestedNodeID
	hasRequestedNode := selectedNodeID != ""

	var (
		nodes           []*protodatabasev1.NodeCoordinates
		readings        []*protodatabasev1.Reading
		prediction      *protodatabasev1.GetForecastResponse
		aggregates      []*protodatabasev1.ClimateAggregate
		readingNodeIDs  []string
		nodesErr        error
		readingsErr     error
		forecastErr     error
		aggregatesErr   error
		readingNodesErr error
	)

	// The node list and the reading node IDs query, and when a node is already
	// requested, the reading, forecast, and aggregate queries run concurrently.
	// Otherwise the per-node queries start once the node list resolves the
	// selected node.
	group := new(errgroup.Group)
	group.Go(func() error {
		nodes, nodesErr = c.db.ListNodeCoordinates(ctx)
		return nil
	})
	group.Go(func() error {
		readingNodeIDs, readingNodesErr = c.db.ListReadingNodeIDs(ctx)
		return nil
	})
	if hasRequestedNode {
		limit := readingsLimitForMaxAge(c.readingMaxAge)
		group.Go(func() error {
			readings, readingsErr = c.db.GetLatestReadings(ctx, selectedNodeID, limit)
			return nil
		})
		group.Go(func() error {
			prediction, forecastErr = c.db.GetForecast(ctx, selectedNodeID)
			return nil
		})
		group.Go(func() error {
			aggregates, aggregatesErr = c.db.GetClimateAggregates(ctx, selectedNodeID, now.Add(-trendWindow), now, trendBucketSeconds)
			return nil
		})
	}
	_ = group.Wait()

	if nodesErr != nil {
		c.log.Warn("Failed to list nodes from database", zap.Error(nodesErr))
		data.NodesError = sectionErrorMessage(
			nodesErr,
			"The station list could not be loaded before the request timed out.",
			"Unable to connect to the weather database to load registered stations.",
		)
	}

	if readingNodesErr != nil {
		c.log.Warn("Failed to list reading node ids from database", zap.Error(readingNodesErr))
	}

	var availableNodeIDs []string
	for _, node := range nodes {
		if node == nil || node.NodeId == "" {
			continue
		}
		availableNodeIDs = append(availableNodeIDs, node.NodeId)
	}
	data.AvailableNodes = availableNodeIDs

	// The default node must be resolved before the coordinate lookup so a
	// plain "/" visit keeps the sun widget and night styling enabled.
	if selectedNodeID == "" && len(availableNodeIDs) > 0 {
		if c.defaultNodeID != "" && slices.Contains(availableNodeIDs, c.defaultNodeID) {
			selectedNodeID = c.defaultNodeID
		} else {
			selectedNodeID = availableNodeIDs[0]
		}
	}

	var selectedLat, selectedLon float64
	hasCoordinates := false
	for _, node := range nodes {
		if node == nil || node.NodeId != selectedNodeID {
			continue
		}
		selectedLat = node.Latitude
		selectedLon = node.Longitude
		hasCoordinates = true
		break
	}

	if nodesErr == nil {
		registered := make(map[string]struct{}, len(availableNodeIDs))
		for _, nodeID := range availableNodeIDs {
			registered[nodeID] = struct{}{}
		}
		for _, nodeID := range readingNodeIDs {
			if nodeID == "" {
				continue
			}
			if _, ok := registered[nodeID]; !ok {
				data.UnregisteredStations = append(data.UnregisteredStations, nodeID)
			}
		}
		sort.Strings(data.UnregisteredStations)
	}

	data.NoNodes = nodesErr == nil && len(availableNodeIDs) == 0
	if selectedNodeID == "" {
		return data
	}
	data.SelectedNodeID = selectedNodeID
	data.RetryURL = buildRetryURL(selectedNodeID)

	if !hasRequestedNode {
		limit := readingsLimitForMaxAge(c.readingMaxAge)
		group = new(errgroup.Group)
		group.Go(func() error {
			readings, readingsErr = c.db.GetLatestReadings(ctx, selectedNodeID, limit)
			return nil
		})
		group.Go(func() error {
			prediction, forecastErr = c.db.GetForecast(ctx, selectedNodeID)
			return nil
		})
		group.Go(func() error {
			aggregates, aggregatesErr = c.db.GetClimateAggregates(ctx, selectedNodeID, now.Add(-trendWindow), now, trendBucketSeconds)
			return nil
		})
		_ = group.Wait()
	}

	if readingsErr != nil {
		c.log.Warn("Failed to fetch latest readings", zap.String("node_id", selectedNodeID), zap.Error(readingsErr))
		data.ReadingsError = sectionErrorMessage(
			readingsErr,
			"Latest sensor readings could not be loaded before the request timed out.",
			"Unable to load the latest readings for this station.",
		)
	} else if len(readings) > 0 {
		merged := mergeLatestReadings(now, readings, c.readingMaxAge)
		latest := pbReadingToView(merged)
		latest.StatusLabel, latest.StatusClass = classifyStationStatus(readingTime(readings[0]), now, readings[0].GetStatus())
		data.LatestReading = &latest
		data.LatestPM = pbLatestPM(now, readings, c.readingMaxAge)

		if hasCoordinates {
			readingTs := readingTime(readings[0])
			if readingTs.IsZero() {
				readingTs = now
			}
			data.IsNight = !isDayTime(readingTs, selectedLat, selectedLon)
			if data.IsNight {
				latest.ConditionIcon = nightIcon(latest.ConditionIcon)
			}
		}
		data.HeroBackdrop = heroBackdropVariant(latest.ConditionLabel, data.IsNight)
	}

	if hasCoordinates {
		sunrise, sunset := sunTimes(selectedLat, selectedLon, now)
		if !sunrise.IsZero() && !sunset.IsZero() {
			data.HasSunTimes = true
			data.Sunrise = sunrise.Format("15:04 UTC")
			data.SunriseISO = sunrise.Format(time.RFC3339)
			data.Sunset = sunset.Format("15:04 UTC")
			data.SunsetISO = sunset.Format(time.RFC3339)
			dayLength := sunset.Sub(sunrise)
			if !now.Before(sunrise) && now.Before(sunset) && dayLength > 0 {
				data.SunIsDay = true
				data.SunArcProgress = math.Max(0, math.Min(1, float64(now.Sub(sunrise))/float64(dayLength)))
				data.SunArcDotX, data.SunArcDotY = sunArcDot(data.SunArcProgress)
				data.SunElapsedArc = sunElapsedPath(100, 90, 90, data.SunArcProgress)
			}
		}
	}

	if forecastErr != nil {
		c.log.Warn("Failed to fetch forecast predictions", zap.String("node_id", selectedNodeID), zap.Error(forecastErr))
		data.ForecastError = sectionErrorMessage(
			forecastErr,
			"Forecast predictions could not be loaded before the request timed out.",
			"Unable to load forecast predictions for this station.",
		)
	} else if prediction != nil {
		hourlyPreds := prediction.GetHourlyPredictions()
		hourly := make([]ForecastItemView, 0, len(hourlyPreds))
		for _, pred := range hourlyPreds {
			if data.HourlyIssuedAt == "" {
				data.HourlyIssuedAt, data.HourlyIssuedAtISO = formatIssueTime(pred.GetIssueTime())
			}
			view := pbHourlyToView(pred)
			if hasCoordinates && view.TargetTimeISO != "" {
				if target, err := time.Parse(time.RFC3339, view.TargetTimeISO); err == nil && !isDayTime(target, selectedLat, selectedLon) {
					view.ConditionIcon = nightIcon(view.ConditionIcon)
				}
			}
			hourly = append(hourly, view)
		}

		dailyPreds := prediction.GetDailyPredictions()
		daily := make([]ForecastItemView, 0, len(dailyPreds))
		for _, pred := range dailyPreds {
			if data.DailyIssuedAt == "" {
				data.DailyIssuedAt, data.DailyIssuedAtISO = formatIssueTime(pred.GetIssueTime())
			}
			daily = append(daily, pbDailyToView(pred))
		}
		for _, item := range daily {
			if item.TimeSubLabel == "Today" {
				data.TodayHigh = item.MaxTemperature
				data.TodayLow = item.MinTemperature
				break
			}
		}

		data.HourlyForecast = hourly
		data.DailyForecast = daily
	}

	if aggregatesErr != nil {
		c.log.Warn("Failed to fetch climate aggregates", zap.String("node_id", selectedNodeID), zap.Error(aggregatesErr))
		data.TrendsError = sectionErrorMessage(
			aggregatesErr,
			"24-hour temperature and pressure trends could not be loaded before the request timed out.",
			"Unable to load 24-hour trends for this station.",
		)
	} else if len(aggregates) > 0 {
		ordered := make([]*protodatabasev1.ClimateAggregate, 0, len(aggregates))
		for _, aggregate := range aggregates {
			if aggregate == nil {
				continue
			}
			ordered = append(ordered, aggregate)
		}
		// The sparklines read left to right as time flows, so sort by bucket
		// start before building the series.
		sort.Slice(ordered, func(i, j int) bool {
			return aggregateBucketStart(ordered[i]).Before(aggregateBucketStart(ordered[j]))
		})

		tempSamples := make([]trendSample, 0, len(ordered))
		pressureSamples := make([]trendSample, 0, len(ordered))
		for _, aggregate := range ordered {
			ts := aggregateBucketStart(aggregate)
			if aggregate.AvgTemperatureC != nil {
				tempSamples = append(tempSamples, trendSample{t: ts, value: float64(*aggregate.AvgTemperatureC)})
			}
			if aggregate.AvgPressureHpa != nil {
				pressureSamples = append(pressureSamples, trendSample{t: ts, value: float64(*aggregate.AvgPressureHpa)})
			}
		}
		if chart := buildTrendChart(tempSamples, "°C", "%.1f°", now, temperatureRiseThreshold); chart != nil {
			data.TempChart = chart
			data.TempSparkPoints = chart.Points
			data.TempSparkMin = chart.MinLabel
			data.TempSparkMax = chart.MaxLabel
			data.TempSparkLatest = chart.LatestLabel
			data.HasTempSpark = true
		}
		if chart := buildTrendChart(pressureSamples, "hPa", "%.0f", now, pressureRiseThreshold); chart != nil {
			data.PressureChart = chart
			data.PressureSparkPoints = chart.Points
			data.PressureSparkMin = chart.MinLabel
			data.PressureSparkMax = chart.MaxLabel
			data.PressureSparkLatest = chart.LatestLabel
			data.HasPressureSpark = true
		}
		if data.TodayHigh == "" || data.TodayLow == "" {
			aggHigh, aggLow := aggregateTemperatureBounds(ordered)
			if data.TodayHigh == "" {
				data.TodayHigh = aggHigh
			}
			if data.TodayLow == "" {
				data.TodayLow = aggLow
			}
		}
		if label, delta := pressureTrend(aggregates, now); label != "" {
			arrow := "▶"
			class := "steady"
			switch label {
			case "Rising":
				arrow = "▲"
				class = "rising"
			case "Falling":
				arrow = "▼"
				class = "falling"
			}
			data.PressureTrend = arrow + " " + label + " · " + delta
			data.PressureTrendClass = class
			data.HasPressureTrend = true
		}
	}

	return data
}

// readingTime returns the UTC reading timestamp, or the zero time when absent.
func readingTime(reading *protodatabasev1.Reading) time.Time {
	if reading == nil || reading.Timestamp == nil {
		return time.Time{}
	}
	return reading.Timestamp.AsTime()
}

// aggregateBucketStart returns the UTC bucket start of a climate aggregate,
// or the zero time when absent.
func aggregateBucketStart(aggregate *protodatabasev1.ClimateAggregate) time.Time {
	if aggregate == nil || aggregate.BucketStart == nil {
		return time.Time{}
	}
	return aggregate.BucketStart.AsTime()
}

// aggregateTemperatureBounds computes the formatted high and low temperatures
// across climate aggregate buckets, falling back to AvgTemperatureC when
// bucket min or max fields are absent.
func aggregateTemperatureBounds(aggregates []*protodatabasev1.ClimateAggregate) (string, string) {
	var (
		hasMin, hasMax bool
		minTemp        float32
		maxTemp        float32
	)
	for _, aggregate := range aggregates {
		if aggregate == nil {
			continue
		}
		low := aggregate.MinTemperatureC
		if low == nil {
			low = aggregate.AvgTemperatureC
		}
		if low != nil {
			if !hasMin || *low < minTemp {
				minTemp = *low
				hasMin = true
			}
		}
		high := aggregate.MaxTemperatureC
		if high == nil {
			high = aggregate.AvgTemperatureC
		}
		if high != nil {
			if !hasMax || *high > maxTemp {
				maxTemp = *high
				hasMax = true
			}
		}
	}
	if !hasMin || !hasMax {
		return "", ""
	}
	return formatFloat(&maxTemp, "%.1f", "°C"), formatFloat(&minTemp, "%.1f", "°C")
}
