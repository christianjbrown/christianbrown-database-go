package database

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const hourSlice = 3600

func newSliceMock(t *testing.T) (*SQLClimateSliceReader, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return NewDefaultClimateSliceReader(db), mock
}

func sliceColumns() []string {
	return []string{"slice_start", "min_temperature", "max_temperature", "min_humidity", "max_humidity"}
}

func TestReadSlicesRaw(t *testing.T) {
	reader, mock := newSliceMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(RawSliceQueryBuilder{}.Build(TableSmartThingsClimate, RawSlices))).
		WithArgs("2026-06-20 18:00:00", "2026-07-20 18:00:00").
		WillReturnRows(sqlmock.NewRows(sliceColumns()).
			AddRow(int64(1784566993), 21.4, 21.4, 58.0, 58.0).
			AddRow(int64(1784567293), nil, nil, nil, nil))

	slices, err := reader.ReadSlices(context.Background(), TableSmartThingsClimate, RawSlices, windowStart, windowEnd)
	if err != nil {
		t.Fatal(err)
	}

	want := []ClimateSlice{
		{Start: 1784566993, MinTemperature: floatPointer(21.4), MaxTemperature: floatPointer(21.4), MinHumidity: floatPointer(58), MaxHumidity: floatPointer(58)},
		{Start: 1784567293},
	}
	if !reflect.DeepEqual(slices, want) {
		t.Fatalf("got %+v", slices)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReadSlicesGrouped(t *testing.T) {
	reader, mock := newSliceMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(GroupedSliceQueryBuilder{}.Build(TableMetOfficeWeather, hourSlice))).
		WillReturnRows(sqlmock.NewRows(sliceColumns()).AddRow(int64(1784566800), 11.8, 12.6, 80.0, 89.0))

	slices, err := reader.ReadSlices(context.Background(), TableMetOfficeWeather, hourSlice, windowStart, windowEnd)
	if err != nil {
		t.Fatal(err)
	}

	if len(slices) != 1 || slices[0].Start != 1784566800 || *slices[0].MaxTemperature != 12.6 {
		t.Fatalf("got %+v", slices)
	}
}

func TestReadSlicesOfAnEmptyWindow(t *testing.T) {
	reader, mock := newSliceMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sliceColumns()))

	slices, err := reader.ReadSlices(context.Background(), TableMetOfficeWeather, RawSlices, windowStart, windowEnd)
	if err != nil || slices == nil || len(slices) != 0 {
		t.Fatalf("got %v %v", slices, err)
	}
}

func TestReadSlicesRefusesAnUnsafeTable(t *testing.T) {
	reader, _ := newSliceMock(t)

	_, err := reader.ReadSlices(context.Background(), "climate`; DROP TABLE x", RawSlices, windowStart, windowEnd)
	if err == nil || !strings.HasPrefix(err.Error(), "invalid table name") {
		t.Fatalf("got %v", err)
	}
}

func TestReadSlicesRefusesANegativeLength(t *testing.T) {
	reader, _ := newSliceMock(t)

	_, err := reader.ReadSlices(context.Background(), TableMetOfficeWeather, -1, windowStart, windowEnd)
	if err == nil || err.Error() != "invalid slice length: -1 seconds" {
		t.Fatalf("got %v", err)
	}
}

func TestReadSlicesReportsAQueryError(t *testing.T) {
	reader, mock := newSliceMock(t)
	cause := errors.New("connection refused")
	mock.ExpectQuery("SELECT").WillReturnError(cause)

	_, err := reader.ReadSlices(context.Background(), TableMetOfficeWeather, hourSlice, windowStart, windowEnd)
	if !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestReadSlicesReportsAScanError(t *testing.T) {
	reader, mock := newSliceMock(t)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sliceColumns()).AddRow("not a time", 1.0, 1.0, 1.0, 1.0))

	_, err := reader.ReadSlices(context.Background(), TableMetOfficeWeather, hourSlice, windowStart, windowEnd)
	if err == nil || !strings.HasPrefix(err.Error(), "reading climate slices") {
		t.Fatalf("got %v", err)
	}
}

func TestReadSlicesReportsARowError(t *testing.T) {
	reader, mock := newSliceMock(t)
	cause := errors.New("lost the connection mid-read")
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(sliceColumns()).
		AddRow(int64(1784566800), 1.0, 1.0, 1.0, 1.0).
		RowError(0, cause))

	_, err := reader.ReadSlices(context.Background(), TableMetOfficeWeather, hourSlice, windowStart, windowEnd)
	if !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestSliceQueries(t *testing.T) {
	raw := "SELECT TIMESTAMPDIFF(SECOND, '1970-01-01 00:00:00', recorded_at) AS slice_start, temperature AS min_temperature, temperature AS max_temperature, humidity AS min_humidity, humidity AS max_humidity FROM `t` WHERE recorded_at >= ? AND recorded_at < ? ORDER BY recorded_at ASC"
	grouped := "SELECT FLOOR(TIMESTAMPDIFF(SECOND, '1970-01-01 00:00:00', recorded_at) / 3600) * 3600 AS slice_start, MIN(temperature) AS min_temperature, MAX(temperature) AS max_temperature, MIN(humidity) AS min_humidity, MAX(humidity) AS max_humidity FROM `t` WHERE recorded_at >= ? AND recorded_at < ? GROUP BY slice_start ORDER BY slice_start ASC"

	if got := (RawSliceQueryBuilder{}).Build("t", RawSlices); got != raw {
		t.Errorf("raw: %s", got)
	}

	if got := (GroupedSliceQueryBuilder{}).Build("t", hourSlice); got != grouped {
		t.Errorf("grouped: %s", got)
	}
}
