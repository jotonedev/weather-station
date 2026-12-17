// Package mocks holds generated GoMock implementations of interfaces shared
// across the common module.
//
//go:generate go tool mockgen -package mocks -destination database_clients.go weather-station/gen/go/weather/database/v1 ReadingDatabaseServiceClient,ReadingAggregateServiceClient,PredictionDatabaseServiceClient,NodeDatabaseServiceClient
package mocks
