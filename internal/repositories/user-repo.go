package repositories

import (
	"coffee-bud/internal/models"
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
)

var ErrNoUser = errors.New("user not found")

// dbExecutor is satisfied by both *sql.DB and *sql.Tx.
type dbExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func AddUser(
	ctx context.Context,
	db dbExecutor,
	data models.User,
) (models.User, error) {
	var newUser models.User

	data.UserId = uuid.New()

	row := db.QueryRowContext(
		ctx,
		"INSERT INTO users (user_id, username, password) VALUES ($1, $2, $3) RETURNING user_id, username, created_at",
		data.UserId,
		data.Username,
		data.Password,
	)

	err := row.Scan(&newUser.UserId, &newUser.Username, &newUser.CreatedTime)
	if err != nil {
		return newUser, err
	}

	return newUser, nil
}

func GetUser(
	ctx context.Context,
	db *sql.DB,
	data models.User,
) (models.User, error) {
	var foundUser models.User

	row := db.QueryRowContext(
		ctx,
		"SELECT user_id, username, password FROM users WHERE username = $1",
		data.Username,
	)

	err := row.Scan(
		&foundUser.UserId,
		&foundUser.Username,
		&foundUser.Password,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return foundUser, ErrNoUser
		}
		return foundUser, err
	}

	return foundUser, nil
}

func GetUserIdByDevice(
	ctx context.Context,
	db *sql.DB,
	deviceId string,
) (uuid.UUID, error) {
	var foundUserId uuid.UUID

	row := db.QueryRowContext(
		ctx,
		"SELECT user_id FROM devices WHERE device_id = $1",
		deviceId,
	)

	if err := row.Scan(&foundUserId); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return foundUserId, ErrNoUser
		}
		return foundUserId, err
	}

	return foundUserId, nil
}
