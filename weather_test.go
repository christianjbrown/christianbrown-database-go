package database

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func newWeatherMock(t *testing.T) (*SQLCurrentWeatherReader, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return NewSQLCurrentWeatherReader(db), mock
}

func weatherColumns() []string {
	return []string{"payload", "recorded_at"}
}

func TestReadCurrentWeather(t *testing.T) {
	reader, mock := newWeatherMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(currentWeatherQuery)).
		WillReturnRows(sqlmock.NewRows(weatherColumns()).AddRow([]byte(`{"temperature":18.5}`), []byte("2026-07-22 14:00:00")))

	weather, err := reader.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if string(weather.Payload) != `{"temperature":18.5}` || !weather.RecordedAt.Equal(time.Date(2026, time.July, 22, 14, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %s %v", weather.Payload, weather.RecordedAt)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReadCurrentWeatherBeforeThereIsARow(t *testing.T) {
	reader, mock := newWeatherMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(weatherColumns()))

	weather, err := reader.Read(context.Background())
	if weather != nil || err != nil {
		t.Fatalf("got %v %v", weather, err)
	}
}

func TestReadCurrentWeatherWithNoPayload(t *testing.T) {
	reader, mock := newWeatherMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(weatherColumns()).AddRow(nil, nil))

	weather, err := reader.Read(context.Background())
	if weather != nil || err != nil {
		t.Fatalf("got %v %v", weather, err)
	}
}

func TestReadCurrentWeatherReportsAQueryError(t *testing.T) {
	reader, mock := newWeatherMock(t)
	mock.ExpectQuery("SELECT").WillReturnError(sql.ErrConnDone)

	if _, err := reader.Read(context.Background()); !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("got %v", err)
	}
}

func TestReadCurrentWeatherReportsABadTime(t *testing.T) {
	reader, mock := newWeatherMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(weatherColumns()).AddRow([]byte(`{}`), "yesterday"))

	if _, err := reader.Read(context.Background()); err == nil || !strings.HasPrefix(err.Error(), "reading current weather") {
		t.Fatalf("got %v", err)
	}
}
