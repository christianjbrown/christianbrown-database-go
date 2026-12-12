package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"
)

const testVerifyAfter = 10 * time.Second

type steppingClock struct {
	now time.Time
}

func (c *steppingClock) Now() time.Time { return c.now }

func (c *steppingClock) advance(d time.Duration) { c.now = c.now.Add(d) }

// fakePooledConn records what reaches the driver's connection.
type fakePooledConn struct {
	pingErr  error
	resetErr error
	pings    int
	resets   int
	closed   bool
}

func (c *fakePooledConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *fakePooledConn) Close() error                        { c.closed = true; return nil }
func (c *fakePooledConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (c *fakePooledConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, driver.ErrSkip
}
func (c *fakePooledConn) PrepareContext(context.Context, string) (driver.Stmt, error) {
	return nil, driver.ErrSkip
}
func (c *fakePooledConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return nil, driver.ErrSkip
}
func (c *fakePooledConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return nil, driver.ErrSkip
}
func (c *fakePooledConn) CheckNamedValue(*driver.NamedValue) error { return nil }
func (c *fakePooledConn) Ping(context.Context) error               { c.pings++; return c.pingErr }
func (c *fakePooledConn) ResetSession(context.Context) error       { c.resets++; return c.resetErr }
func (c *fakePooledConn) IsValid() bool                            { return true }

// bareConn is a connection with none of the optional driver interfaces.
type bareConn struct {
	closed bool
}

func (c *bareConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *bareConn) Close() error                        { c.closed = true; return nil }
func (c *bareConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }

type fakeDriver struct{}

func (fakeDriver) Open(string) (driver.Conn, error) { return nil, driver.ErrSkip }

// fakeConnector hands out its connections in order.
type fakeConnector struct {
	conns    []driver.Conn
	err      error
	connects int
}

func (c *fakeConnector) Connect(context.Context) (driver.Conn, error) {
	if c.err != nil {
		return nil, c.err
	}

	conn := c.conns[c.connects]
	c.connects++

	return conn, nil
}

func (c *fakeConnector) Driver() driver.Driver { return fakeDriver{} }

func connectVerified(t *testing.T, inner *fakePooledConn, clock Clock) driver.SessionResetter {
	t.Helper()

	connector := NewVerifyingConnector(&fakeConnector{conns: []driver.Conn{inner}}, clock, testVerifyAfter)
	conn, err := connector.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	return conn.(driver.SessionResetter)
}

func TestVerifyingConnectorPassesOnAConnectError(t *testing.T) {
	cause := errors.New("refused")
	connector := NewVerifyingConnector(&fakeConnector{err: cause}, &steppingClock{}, testVerifyAfter)

	if _, err := connector.Connect(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
}

func TestVerifyingConnectorRefusesAndClosesAConnectionItCannotVerify(t *testing.T) {
	bare := &bareConn{}
	connector := NewVerifyingConnector(&fakeConnector{conns: []driver.Conn{bare}}, &steppingClock{}, testVerifyAfter)

	if _, err := connector.Connect(context.Background()); err == nil || err.Error() != errorConnectionCannotBeVerified {
		t.Fatalf("got %v", err)
	}

	if !bare.closed {
		t.Fatal("the unusable connection was left open")
	}
}

func TestVerifyingConnectorKeepsTheDriver(t *testing.T) {
	connector := NewVerifyingConnector(&fakeConnector{}, &steppingClock{}, testVerifyAfter)

	if _, ok := connector.Driver().(fakeDriver); !ok {
		t.Fatalf("got %T", connector.Driver())
	}
}

func TestAConnectionDrawnAgainSoonIsNotPinged(t *testing.T) {
	inner := &fakePooledConn{}
	clock := &steppingClock{}
	conn := connectVerified(t, inner, clock)

	clock.advance(testVerifyAfter - time.Nanosecond)
	if err := conn.ResetSession(context.Background()); err != nil {
		t.Fatal(err)
	}

	if inner.resets != 1 || inner.pings != 0 {
		t.Fatalf("got %+v", inner)
	}
}

func TestAConnectionDrawnAfterAPauseIsPinged(t *testing.T) {
	inner := &fakePooledConn{}
	clock := &steppingClock{}
	conn := connectVerified(t, inner, clock)

	clock.advance(testVerifyAfter)
	if err := conn.ResetSession(context.Background()); err != nil {
		t.Fatal(err)
	}

	if inner.pings != 1 {
		t.Fatalf("got %d pings", inner.pings)
	}
}

func TestThePauseCountsFromTheLastDraw(t *testing.T) {
	inner := &fakePooledConn{}
	clock := &steppingClock{}
	conn := connectVerified(t, inner, clock)

	for range 3 {
		clock.advance(testVerifyAfter - time.Nanosecond)
		if err := conn.ResetSession(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	if inner.pings != 0 {
		t.Fatalf("got %d pings", inner.pings)
	}
}

func TestAConnectionThatFailsItsPingIsBad(t *testing.T) {
	inner := &fakePooledConn{pingErr: errors.New("invalid connection")}
	clock := &steppingClock{}
	conn := connectVerified(t, inner, clock)

	clock.advance(testVerifyAfter)
	if err := conn.ResetSession(context.Background()); !errors.Is(err, driver.ErrBadConn) {
		t.Fatalf("got %v", err)
	}
}

func TestADriverResetErrorIsPassedOnWithoutAPing(t *testing.T) {
	cause := errors.New("closed")
	inner := &fakePooledConn{resetErr: cause}
	clock := &steppingClock{}
	conn := connectVerified(t, inner, clock)

	clock.advance(testVerifyAfter)
	if err := conn.ResetSession(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}

	if inner.pings != 0 {
		t.Fatalf("got %d pings", inner.pings)
	}
}

func TestThePoolReplacesAConnectionTheServerDropped(t *testing.T) {
	dropped := &fakePooledConn{}
	fresh := &fakePooledConn{}
	inner := &fakeConnector{conns: []driver.Conn{dropped, fresh}}
	clock := &steppingClock{}
	db := sql.OpenDB(NewVerifyingConnector(inner, clock, testVerifyAfter))
	t.Cleanup(func() { _ = db.Close() })

	if err := db.PingContext(context.Background()); err != nil {
		t.Fatal(err)
	}

	dropped.pingErr = errors.New("invalid connection")
	clock.advance(testVerifyAfter)
	if err := db.PingContext(context.Background()); err != nil {
		t.Fatal(err)
	}

	if inner.connects != 2 || !dropped.closed || fresh.pings != 1 {
		t.Fatalf("connects %d, dropped %+v, fresh %+v", inner.connects, dropped, fresh)
	}
}

func TestSystemClockReadsTheMachineClock(t *testing.T) {
	before := time.Now()
	now := SystemClock{}.Now()

	if now.Before(before) || time.Since(now) > time.Minute {
		t.Fatalf("got %v", now)
	}
}
