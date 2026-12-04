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

func newSensorMock(t *testing.T) (*SQLSensorLister, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return NewSQLSensorLister(db), mock
}

func sensorColumns() []string {
	return []string{"device_id", "label", "room", "temperature", "temperature_at", "humidity", "humidity_at"}
}

func stringPointer(value string) *string {
	return &value
}

func timePointer(value time.Time) *time.Time {
	return &value
}

func TestListAllSensors(t *testing.T) {
	lister, mock := newSensorMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(sensorsQuery)).
		WillReturnRows(sqlmock.NewRows(sensorColumns()).
			AddRow("sensor-1", []byte("Sample sensor"), []byte("Sample room"), 20.5, []byte("2026-07-22 14:00:00"), 48.25, []byte("2026-07-22 13:30:00")).
			AddRow("sensor-2", nil, nil, nil, nil, nil, nil))

	sensors, err := lister.ListAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := []Sensor{
		{
			DeviceID:      "sensor-1",
			Label:         stringPointer("Sample sensor"),
			Room:          stringPointer("Sample room"),
			Temperature:   floatPointer(20.5),
			TemperatureAt: timePointer(time.Date(2026, time.July, 22, 14, 0, 0, 0, time.UTC)),
			Humidity:      floatPointer(48.25),
			HumidityAt:    timePointer(time.Date(2026, time.July, 22, 13, 30, 0, 0, time.UTC)),
		},
		{DeviceID: "sensor-2"},
	}
	if !reflect.DeepEqual(sensors, want) {
		t.Fatalf("got %+v", sensors)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListAllWithNoSensors(t *testing.T) {
	lister, mock := newSensorMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sensorColumns()))

	sensors, err := lister.ListAll(context.Background())
	if err != nil || sensors == nil || len(sensors) != 0 {
		t.Fatalf("got %v %v", sensors, err)
	}
}

func TestListAllReportsAQueryError(t *testing.T) {
	lister, mock := newSensorMock(t)
	cause := errors.New("connection refused")
	mock.ExpectQuery("SELECT").WillReturnError(cause)

	if _, err := lister.ListAll(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestListAllReportsAScanError(t *testing.T) {
	lister, mock := newSensorMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sensorColumns()).
		AddRow("sensor-1", nil, nil, "not a number", nil, nil, nil))

	if _, err := lister.ListAll(context.Background()); err == nil || !strings.HasPrefix(err.Error(), "reading sensors") {
		t.Fatalf("got %v", err)
	}
}

func TestListAllReportsABadTemperatureTime(t *testing.T) {
	lister, mock := newSensorMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sensorColumns()).
		AddRow("sensor-1", nil, nil, 20.5, "yesterday", nil, nil))

	if _, err := lister.ListAll(context.Background()); err == nil || !strings.Contains(err.Error(), `parsing timestamp "yesterday"`) {
		t.Fatalf("got %v", err)
	}
}

func TestListAllReportsABadHumidityTime(t *testing.T) {
	lister, mock := newSensorMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sensorColumns()).
		AddRow("sensor-1", nil, nil, nil, nil, 48.0, "yesterday"))

	if _, err := lister.ListAll(context.Background()); err == nil || !strings.Contains(err.Error(), `parsing timestamp "yesterday"`) {
		t.Fatalf("got %v", err)
	}
}

func TestListAllReportsARowError(t *testing.T) {
	lister, mock := newSensorMock(t)
	cause := errors.New("lost the connection mid-read")
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sensorColumns()).
		AddRow("sensor-1", nil, nil, nil, nil, nil, nil).
		RowError(0, cause))

	if _, err := lister.ListAll(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}
