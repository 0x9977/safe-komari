package server

import (
	"context"

	"github.com/komari-monitor/komari/utils/geoip"
)

// InitProviders initializes providers needed by the normal application.
func (a *App) InitProviders() error {
	go geoip.InitGeoIp()
	a.addCleanup("geoip", func(context.Context) error { return geoip.Shutdown() })
	return nil
}
