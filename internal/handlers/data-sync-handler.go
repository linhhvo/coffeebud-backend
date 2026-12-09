package handlers

import (
	"coffee-bud/internal/middleware"
	"coffee-bud/internal/models"
	"coffee-bud/internal/repositories"
	"coffee-bud/internal/websocket"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

func SyncDataHandler(hub *websocketServer.Hub, db *sql.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		var events []models.ActivityEvent

		var device models.Device

		// bind device Id
		if err := c.ShouldBindUri(&device); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(err)
			return
		}

		// bind battery level
		if err := c.ShouldBindQuery(&device); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(err)
			return
		}

		// an absent battery keeps the last reported level
		var battery *int
		if raw, ok := c.GetQuery("battery"); ok && raw != "" {
			battery = &device.BatteryLevel
		}

		// bind the body; `null` means there are no new events
		if err := c.ShouldBindJSON(&events); err != nil {
			c.Status(http.StatusBadRequest)
			c.Error(fmt.Errorf("failed to parse payload data -- %v", err.Error()))
			return
		}

		if len(events) > 100 {
			c.Status(http.StatusBadRequest)
			c.Error(errors.New("too many events in one sync"))
			return
		}

		// check if device is already in the system
		dbDevice, err := repositories.GetDeviceById(ctx, db, device.DeviceId)
		if err != nil {
			if errors.Is(err, repositories.ErrNoDevice) {
				c.Status(http.StatusNotFound)
				c.Error(errors.New("device hasn't been claimed by a user"))
				return
			}
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		if dbDevice.Status != "confirmed" {
			c.Status(http.StatusConflict)
			c.Error(errors.New("device is not confirmed"))
			return
		}

		// check to see if there are changes to habit rules to notify device.
		// Must run before UpdateDevice bumps last_synced_at.
		configChanged, err := repositories.HasPendingConfigChanges(ctx, db, device.DeviceId)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		// add activity events
		for _, event := range events {
			event.DeviceId = device.DeviceId
			err := repositories.AddActivity(ctx, db, event)
			if err != nil {
				c.Status(http.StatusInternalServerError)
				c.Error(fmt.Errorf("failed to add activity -- %v", err.Error()))
				return
			}
		}

		// calculate mood before bumping last_synced_at, so a failure leaves the
		// Rules-Need-Update flag intact for the device's retry
		pet, stat, err := repositories.UpdateMood(ctx, db, dbDevice.UserId, time.Now())
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		// update device info last, so a failed sync leaves the device untouched
		device, err = repositories.UpdateDevice(ctx, db, device, battery)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(err)
			return
		}

		hub.Broadcast <- models.WebSocketPayload{
			EventType: "DEVICE_UPDATED",
			EventData: device,
			UserId:    device.UserId,
		}

		hub.Broadcast <- models.WebSocketPayload{
			EventType: "DATA_UPDATED",
			EventData: stat,
			UserId:    device.UserId,
		}

		c.Header("Rules-Need-Update", strconv.Itoa(configChanged))
		middleware.SuccessResponse(c, 200, pet)
	}
}
