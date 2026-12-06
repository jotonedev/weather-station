package pgwire

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	wire "github.com/jeroenrinzema/psql-wire"
	"go.uber.org/fx"
	"go.uber.org/zap"

	duckdb "weather-station/database/client"
)

var paramPlaceholderPattern = regexp.MustCompile(`\$\d+`)

// Server exposes a read-only PostgreSQL wire protocol endpoint backed by DuckDB.
type Server struct {
	cfg *Config
	db  *sql.DB
	log *zap.Logger
	sem chan struct{}
	srv *wire.Server
	ln  net.Listener
}

// NewServer creates and wires a PostgreSQL wire protocol server into the fx lifecycle.
func NewServer(lc fx.Lifecycle, cfg *Config, client *duckdb.Client, log *zap.Logger) (*Server, error) {
	s := &Server{
		cfg: cfg,
		db:  client.DB(),
		log: log,
		sem: make(chan struct{}, cfg.MaxConcurrent),
	}

	if cfg.Address == "" {
		log.Info("PostgreSQL wire server disabled (PGWIRE_ADDRESS not set)")
		return s, nil
	}

	wireSrv, err := wire.NewServer(
		s.parseQuery,
		wire.SessionAuthStrategy(wire.ClearTextPassword(s.authenticate)),
		wire.Version("15.0"),
		wire.WithShutdownTimeout(5*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("create pgwire server: %w", err)
	}
	s.srv = wireSrv

	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			ln, err := net.Listen("tcp", cfg.Address)
			if err != nil {
				return fmt.Errorf("listen pgwire on %q: %w", cfg.Address, err)
			}
			s.ln = ln
			go func() {
				if err := s.srv.Serve(ln); err != nil && !errors.Is(err, net.ErrClosed) {
					s.log.Error("PostgreSQL wire server stopped unexpectedly", zap.Error(err))
				}
			}()
			s.log.Info("PostgreSQL wire server listening",
				zap.String("address", ln.Addr().String()),
				zap.Duration("query_timeout", cfg.QueryTimeout),
				zap.Int("max_concurrent", cfg.MaxConcurrent),
			)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			s.log.Info("Shutting down PostgreSQL wire server")
			if err := s.srv.Shutdown(ctx); err != nil && !errors.Is(err, net.ErrClosed) {
				return err
			}
			return nil
		},
	})

	return s, nil
}

// Addr returns the bound listener address, or "" if the server is not listening.
func (s *Server) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

func (s *Server) authenticate(ctx context.Context, _ string, username, password string) (context.Context, bool, error) {
	userMatch := subtle.ConstantTimeCompare([]byte(username), []byte(s.cfg.Username)) == 1
	passMatch := subtle.ConstantTimeCompare([]byte(password), []byte(s.cfg.Password)) == 1
	if !userMatch || !passMatch {
		s.log.Warn("Rejected pgwire authentication attempt", zap.String("username", username))
		return ctx, false, nil
	}
	return ctx, true, nil
}

func (s *Server) parseQuery(ctx context.Context, q wire.Query) (wire.PreparedStatements, error) {
	cleaned, kind, err := classifyQuery(q.Query)
	if err != nil {
		return nil, err
	}

	if kind == querySessionNoop {
		stmt := wire.NewStatement(func(_ context.Context, writer wire.DataWriter, _ []wire.Parameter) error {
			return writer.Complete("OK")
		})
		return wire.Prepared(stmt), nil
	}

	cols, err := s.describeColumns(ctx, cleaned)
	if err != nil {
		return nil, err
	}

	paramOIDs := q.ParameterOIDs
	if len(paramOIDs) == 0 {
		paramOIDs = wire.ParseParameters(cleaned)
	}

	stmt := wire.NewStatement(
		func(execCtx context.Context, writer wire.DataWriter, params []wire.Parameter) error {
			return s.executeReadOnly(execCtx, writer, cleaned, paramOIDs, cols, params)
		},
		wire.WithColumns(cols),
		wire.WithParameters(paramOIDs),
	)
	return wire.Prepared(stmt), nil
}

func (s *Server) describeColumns(ctx context.Context, cleanedSQL string) (wire.Columns, error) {
	//nolint:gosec // G202: cleanedSQL is validated as a single read-only statement by classifyQuery.
	describeSQL := "DESCRIBE " + paramPlaceholderPattern.ReplaceAllString(cleanedSQL, "NULL")
	qCtx, cancel := context.WithTimeout(ctx, s.cfg.QueryTimeout)
	defer cancel()

	rows, err := s.db.QueryContext(qCtx, describeSQL)
	if err != nil {
		return nil, fmt.Errorf("describe query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var cols wire.Columns
	for rows.Next() {
		var name, colType string
		var nullable, key, defVal, extra sql.NullString
		if err := rows.Scan(&name, &colType, &nullable, &key, &defVal, &extra); err != nil {
			return nil, fmt.Errorf("scan describe row: %w", err)
		}
		cols = append(cols, wire.Column{
			Name:  name,
			Oid:   duckTypeToPgOID(colType),
			Width: 256,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read describe rows: %w", err)
	}
	return cols, nil
}

func (s *Server) executeReadOnly(
	ctx context.Context,
	writer wire.DataWriter,
	cleanedSQL string,
	paramOIDs []uint32,
	cols wire.Columns,
	params []wire.Parameter,
) error {
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	args, err := decodeParameters(paramOIDs, params)
	if err != nil {
		return err
	}

	qCtx, cancel := context.WithTimeout(ctx, s.cfg.QueryTimeout)
	defer cancel()

	rows, err := s.db.QueryContext(qCtx, cleanedSQL, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	colCount := len(cols)
	dest := make([]any, colCount)
	destPtrs := make([]any, colCount)
	for i := range dest {
		destPtrs[i] = &dest[i]
	}

	var count uint32
	for rows.Next() {
		if err := rows.Scan(destPtrs...); err != nil {
			return fmt.Errorf("scan row: %w", err)
		}
		rowVals := make([]any, colCount)
		for i, v := range dest {
			rowVals[i] = normalizeValue(v, cols[i].Oid)
		}
		if err := writer.Row(rowVals); err != nil {
			return err
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}

	return writer.Complete(fmt.Sprintf("SELECT %d", count))
}

func decodeParameters(paramOIDs []uint32, params []wire.Parameter) ([]any, error) {
	args := make([]any, len(params))
	for i, p := range params {
		if p.Value() == nil {
			args[i] = nil
			continue
		}
		oid := uint32(pgtype.TextOID)
		if i < len(paramOIDs) && paramOIDs[i] != 0 {
			oid = paramOIDs[i]
		}
		val, err := p.Scan(oid)
		if err != nil {
			// Fallback to raw text when pgx does not have a specific codec for the OID.
			args[i] = string(p.Value())
			continue
		}
		args[i] = val
	}
	return args, nil
}

func duckTypeToPgOID(duckType string) uint32 {
	t := strings.ToUpper(strings.TrimSpace(duckType))
	if idx := strings.IndexByte(t, '('); idx != -1 {
		t = t[:idx]
	}
	switch t {
	case "BOOLEAN", "BOOL":
		return pgtype.BoolOID
	case "TINYINT", "SMALLINT", "INT2", "UTINYINT":
		return pgtype.Int2OID
	case "INTEGER", "INT", "INT4", "MEDIUMINT", "USMALLINT":
		return pgtype.Int4OID
	case "BIGINT", "INT8", "HUGEINT", "UINTEGER", "UBIGINT", "UHUGEINT":
		return pgtype.Int8OID
	case "FLOAT", "FLOAT4", "REAL":
		return pgtype.Float4OID
	case "DOUBLE", "FLOAT8", "DECIMAL", "NUMERIC":
		return pgtype.Float8OID
	case "DATE":
		return pgtype.DateOID
	case "TIMESTAMP", "DATETIME", "TIMESTAMP_S", "TIMESTAMP_MS", "TIMESTAMP_NS":
		return pgtype.TimestampOID
	case "TIMESTAMPTZ", "TIMESTAMP WITH TIME ZONE":
		return pgtype.TimestamptzOID
	default:
		return pgtype.TextOID
	}
}

func normalizeValue(v any, oid uint32) any {
	if v == nil {
		return nil
	}
	if oid == pgtype.TextOID {
		switch tv := v.(type) {
		case string:
			return tv
		case []byte:
			return string(tv)
		default:
			return fmt.Sprint(tv)
		}
	}
	switch n := v.(type) {
	case int8:
		return int16(n)
	case uint8:
		return int16(n)
	case uint16:
		return int32(n)
	case uint32:
		return int64(n)
	case uint64:
		if n <= math.MaxInt64 {
			return int64(n)
		}
		return fmt.Sprint(n)
	case float32:
		if oid == pgtype.Float8OID {
			return float64(n)
		}
		return n
	case float64:
		if oid == pgtype.Float4OID {
			return float32(n)
		}
		return n
	default:
		return v
	}
}
