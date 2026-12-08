package repositories

import (
	"coffee-bud/internal/models"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

var ErrNoDevice = errors.New("device not found")

func AddDevice(
	ctx context.Context,
	db *sql.DB,
	data models.Device,
) (models.Device, error) {
	var device models.Device

	row := db.QueryRowContext(
		ctx,
		"INSERT INTO devices (device_id, user_id, battery_level) VALUES ($1,$2, $3) RETURNING device_id, user_id, status",
		data.DeviceId,
		data.UserId,
		data.BatteryLevel,
	)

	err := row.Scan(
		&device.DeviceId,
		&device.UserId,
		&device.Status,
	)
	if err != nil {
		if strings.Contains(err.Error(), "violates foreign key constraint") {
			return device, ErrNoUser
		}
		return device, err
	}

	return device, nil
}

// UpdateDevice stores the device state. battery is nil when the client sent no
// level: the last reported value is kept, or 0 if none was ever reported.
func UpdateDevice(
	ctx context.Context,
	db *sql.DB,
	data models.Device,
	battery *int,
) (models.Device, error) {
	var device models.Device

	row := db.QueryRowContext(
		ctx,
		"UPDATE devices SET battery_level=COALESCE($1, battery_level, 0), status=(CASE WHEN $2 = '' THEN status ELSE $2 END), last_synced_at=CURRENT_TIMESTAMP, paired_at=(CASE WHEN $2 = '' THEN paired_at ELSE CURRENT_TIMESTAMP END) WHERE device_id=$3 RETURNING device_id, user_id, status, battery_level, last_synced_at, paired_at",
		battery,
		data.Status,
		data.DeviceId,
	)

	err := row.Scan(
		&device.DeviceId,
		&device.UserId,
		&device.Status,
		&device.BatteryLevel,
		&device.LastSyncTime,
		&device.PairedTime,
	)
	if err != nil {
		return device, err
	}

	return device, nil
}

func GetDeviceById(
	ctx context.Context,
	db *sql.DB,
	deviceId string,
) (models.Device, error) {
	var device models.Device

	row := db.QueryRowContext(
		ctx,
		"SELECT device_id, user_id, status, battery_level, last_synced_at, paired_at FROM devices WHERE device_id = $1",
		deviceId,
	)

	err := row.Scan(
		&device.DeviceId,
		&device.UserId,
		&device.Status,
		&device.BatteryLevel,
		&device.LastSyncTime,
		&device.PairedTime,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return device, ErrNoDevice
		}
		return device, err
	}

	// check if user_id is a valid UUID
	if device.UserId == uuid.Nil {
		return device, fmt.Errorf("user ID is invalid")
	}

	return device, nil
}

func GetDeviceByUser(ctx context.Context, db *sql.DB, userId uuid.UUID) ([]models.Device, error) {
	var devices []models.Device

	rows, err := db.QueryContext(ctx, "SELECT device_id, user_id, status, battery_level, last_synced_at, paired_at FROM devices WHERE user_id = $1", userId)
	if err != nil {
		return devices, err
	}

	defer rows.Close()

	for rows.Next() {
		var device models.Device
		err := rows.Scan(
			&device.DeviceId,
			&device.UserId,
			&device.Status,
			&device.BatteryLevel,
			&device.LastSyncTime,
			&device.PairedTime,
		)
		if err != nil {
			return devices, err
		}

		devices = append(devices, device)
	}

	if err := rows.Close(); err != nil {
		return devices, fmt.Errorf("error closing database rows: %v", err)
	}

	// last error encountered by Rows.Scan
	if err := rows.Err(); err != nil {
		return devices, err
	}

	return devices, nil
}

func DeleteDevice(
	ctx context.Context,
	db *sql.DB,
	deviceId string,
	userId uuid.UUID,
) error {
	result, err := db.ExecContext(
		ctx,
		"DELETE FROM devices WHERE device_id=$1 AND user_id=$2",
		deviceId,
		userId,
	)

	if err != nil {
		return err
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rows == 0 {
		return ErrNoDevice
	}

	if rows != 1 {
		return fmt.Errorf("expected single row affected, got %d rows affected", rows)
	}

	return nil
}
