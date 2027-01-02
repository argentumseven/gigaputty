package main

import (
	"context"
	"time"

	"gioui.org/app"
	"github.com/godbus/dbus/v5"
)

// attention shows a notification of the desktop. Not every system has one.
func attention(app.ViewEvent) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer bus.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bus.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").CallWithContext(ctx, "org.freedesktop.Notifications.Notify", 0,
		"GigaPuTTY", uint32(0), "gigaputty", "Output has stopped", "A session that you wait for has been silent for 10 seconds.",
		[]string{}, map[string]dbus.Variant{"transient": dbus.MakeVariant(true)}, int32(-1))
}
