package database

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestConvertAUnixSocketDSN(t *testing.T) {
	config, err := DoctrineDSNConverter{}.Convert("mysql://user:p%40ss@localhost/schema?unix_socket=/cloudsql/project:region:instance&driver=pdo_mysql")
	if err != nil {
		t.Fatal(err)
	}

	if config.User != "user" || config.Passwd != "p@ss" || config.DBName != "schema" || config.Net != "unix" || config.Addr != "/cloudsql/project:region:instance" {
		t.Fatalf("got %+v", config)
	}

	if config.ParseTime {
		t.Fatal("ParseTime would turn DATE() into a time.Time the reader scans as a string")
	}
}

func TestConvertATCPDSN(t *testing.T) {
	cases := map[string]string{
		"mysql://user:pw@db.example/schema":      "db.example:3306",
		"mysql://user:pw@db.example:3307/schema": "db.example:3307",
		"mysql://user@[::1]/schema":              "[::1]:3306",
	}

	for dsn, addr := range cases {
		config, err := DoctrineDSNConverter{}.Convert(dsn)
		if err != nil {
			t.Fatal(err)
		}

		if config.Net != "tcp" || config.Addr != addr {
			t.Errorf("%s: got %s %s", dsn, config.Net, config.Addr)
		}
	}
}

func TestConvertRefusesABadDSN(t *testing.T) {
	cases := map[string]string{
		"mysql://user:pw@host:port/schema": "parsing the database DSN",
		"pgsql://user:pw@host/schema":      `the database DSN scheme is "pgsql", not mysql`,
		"mysql://user:pw@host/":            "the database DSN names no schema",
		"mysql://user:pw@/schema":          "the database DSN has neither a host nor a unix_socket",
	}

	for dsn, want := range cases {
		if _, err := (DoctrineDSNConverter{}).Convert(dsn); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: got %v", dsn, err)
		}
	}
}

type stubConverter struct {
	config *mysql.Config
	err    error
}

func (c stubConverter) Convert(string) (*mysql.Config, error) {
	return c.config, c.err
}

func TestOpenDoctrineDSN(t *testing.T) {
	db, err := OpenDoctrineDSN(DoctrineDSNConverter{}, "mysql://user:pw@localhost/schema?unix_socket=/tmp/none.sock", PoolSettings{MaxIdleTime: time.Minute, MaxLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
}

func TestOpenDoctrineDSNPassesOnAConversionError(t *testing.T) {
	cause := errors.New("bad")
	if _, err := OpenDoctrineDSN(stubConverter{err: cause}, "", PoolSettings{}); !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenDoctrineDSNRefusesAConfigTheDriverRejects(t *testing.T) {
	config := mysql.NewConfig()
	config.TLSConfig = "no-such-registered-config"

	if _, err := OpenDoctrineDSN(stubConverter{config: config}, "", PoolSettings{}); err == nil {
		t.Fatal("expected an error")
	}
}
