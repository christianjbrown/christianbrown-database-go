package database

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

var (
	windowStart = time.Date(2026, time.June, 20, 18, 0, 0, 0, time.UTC)
	windowEnd   = time.Date(2026, time.July, 20, 18, 0, 0, 0, time.UTC)
)

func floatPointer(value float64) *float64 {
	return &value
}

func newMock(t *testing.T) (*SQLClimateHistoryReader, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return NewDefaultClimateHistoryReader(db), mock
}

func bucketColumns() []string {
	return []string{"bucket_date", "bucket_hour", "min_temperature", "max_temperature", "min_humidity", "max_humidity"}
}

func TestReadDaily(t *testing.T) {
	reader, mock := newMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(DailyClimateQueryBuilder{}.Build(TableSmartThingsClimate))).
		WithArgs("2026-06-20 18:00:00", "2026-07-20 18:00:00").
		WillReturnRows(sqlmock.NewRows(bucketColumns()).
			AddRow([]byte("2026-07-19"), nil, 19.3, 24.1, 41.2, 58.7).
			AddRow([]byte("2026-07-20"), nil, nil, nil, nil, nil))

	inParis := windowStart.In(time.FixedZone("CEST", 2*60*60))
	buckets, err := reader.Read(context.Background(), TableSmartThingsClimate, ResolutionDaily, inParis, windowEnd)
	if err != nil {
		t.Fatal(err)
	}

	want := []ClimateBucket{
		{Date: "2026-07-19", MinTemperature: floatPointer(19.3), MaxTemperature: floatPointer(24.1), MinHumidity: floatPointer(41.2), MaxHumidity: floatPointer(58.7)},
		{Date: "2026-07-20"},
	}
	if !reflect.DeepEqual(buckets, want) {
		t.Fatalf("got %+v", buckets)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReadHourly(t *testing.T) {
	reader, mock := newMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(HourlyClimateQueryBuilder{}.Build(TableMetOfficeWeather))).
		WillReturnRows(sqlmock.NewRows(bucketColumns()).AddRow("2026-07-19", int64(7), 11.8, 22.6, 44.0, 89.0))

	buckets, err := reader.Read(context.Background(), TableMetOfficeWeather, ResolutionHourly, windowStart, windowEnd)
	if err != nil {
		t.Fatal(err)
	}

	if len(buckets) != 1 || *buckets[0].Hour != 7 || *buckets[0].MaxHumidity != 89 {
		t.Fatalf("got %+v", buckets)
	}
}

func TestReadAnEmptyWindow(t *testing.T) {
	reader, mock := newMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(bucketColumns()))

	buckets, err := reader.Read(context.Background(), TableMetOfficeWeather, ResolutionDaily, windowStart, windowEnd)
	if err != nil || buckets == nil || len(buckets) != 0 {
		t.Fatalf("got %v %v", buckets, err)
	}
}

func TestReadRefusesAnUnsafeTable(t *testing.T) {
	reader, _ := newMock(t)

	_, err := reader.Read(context.Background(), "climate`; DROP TABLE x", ResolutionDaily, windowStart, windowEnd)
	if err == nil || !strings.HasPrefix(err.Error(), "invalid table name") {
		t.Fatalf("got %v", err)
	}
}

func TestReadRefusesAnUnknownResolution(t *testing.T) {
	reader, _ := newMock(t)

	_, err := reader.Read(context.Background(), TableMetOfficeWeather, Resolution("weekly"), windowStart, windowEnd)
	if err == nil || err.Error() != "invalid resolution: weekly" {
		t.Fatalf("got %v", err)
	}
}

func TestReadReportsAQueryError(t *testing.T) {
	reader, mock := newMock(t)
	cause := errors.New("connection refused")
	mock.ExpectQuery("SELECT").WillReturnError(cause)

	_, err := reader.Read(context.Background(), TableMetOfficeWeather, ResolutionDaily, windowStart, windowEnd)
	if !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestReadReportsAScanError(t *testing.T) {
	reader, mock := newMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(bucketColumns()).AddRow("2026-07-19", "not an hour", 1.0, 1.0, 1.0, 1.0))

	_, err := reader.Read(context.Background(), TableMetOfficeWeather, ResolutionHourly, windowStart, windowEnd)
	if err == nil || !strings.HasPrefix(err.Error(), "reading climate history") {
		t.Fatalf("got %v", err)
	}
}

func TestReadReportsARowError(t *testing.T) {
	reader, mock := newMock(t)
	cause := errors.New("lost the connection mid-read")
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(bucketColumns()).
		AddRow("2026-07-19", nil, 1.0, 1.0, 1.0, 1.0).
		RowError(0, cause))

	_, err := reader.Read(context.Background(), TableMetOfficeWeather, ResolutionDaily, windowStart, windowEnd)
	if !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestQueriesMatchThePHPReader(t *testing.T) {
	daily := "SELECT DATE(recorded_at) AS bucket_date, NULL AS bucket_hour, MIN(temperature) AS min_temperature, MAX(temperature) AS max_temperature, MIN(humidity) AS min_humidity, MAX(humidity) AS max_humidity FROM `t` WHERE recorded_at >= ? AND recorded_at < ? GROUP BY bucket_date ORDER BY bucket_date ASC"
	hourly := "SELECT DATE(recorded_at) AS bucket_date, HOUR(recorded_at) AS bucket_hour, MIN(temperature) AS min_temperature, MAX(temperature) AS max_temperature, MIN(humidity) AS min_humidity, MAX(humidity) AS max_humidity FROM `t` WHERE recorded_at >= ? AND recorded_at < ? GROUP BY bucket_date, bucket_hour ORDER BY bucket_date ASC, bucket_hour ASC"

	if got := (DailyClimateQueryBuilder{}).Build("t"); got != daily {
		t.Errorf("daily: %s", got)
	}

	if got := (HourlyClimateQueryBuilder{}).Build("t"); got != hourly {
		t.Errorf("hourly: %s", got)
	}
}
