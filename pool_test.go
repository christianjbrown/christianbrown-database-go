package database

import (
	"testing"
	"time"
)

type recordingPool struct {
	idle     time.Duration
	lifetime time.Duration
}

func (p *recordingPool) SetConnMaxIdleTime(d time.Duration) { p.idle = d }
func (p *recordingPool) SetConnMaxLifetime(d time.Duration) { p.lifetime = d }

func TestPoolSettingsApplyBothLimits(t *testing.T) {
	pool := &recordingPool{}
	PoolSettings{MaxIdleTime: time.Minute, MaxLifetime: time.Hour}.ApplyTo(pool)

	if pool.idle != time.Minute || pool.lifetime != time.Hour {
		t.Fatalf("got %+v", pool)
	}
}
