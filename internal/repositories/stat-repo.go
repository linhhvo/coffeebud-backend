package repositories

import (
	"coffee-bud/internal/models"
	"coffee-bud/internal/utils"
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func GetWeeklyStat(
	ctx context.Context,
	db *sql.DB,
	userId uuid.UUID,
	targetDate time.Time,
) ([]models.DailyStats, error) {
	weekStat := make([]models.DailyStats, 7)
	week := utils.GetWeekDates(targetDate)

	config, err := GetConfigByUser(ctx, db, userId)
	if err != nil {
		return weekStat, err
	}

	for i, d := range week {
		weekStat[i], err = calculateMood(ctx, db, userId, d, config)
		if err != nil {
			return weekStat, fmt.Errorf("error getting stat for %s: %v", d.Weekday(), err)
		}
	}
	return weekStat, nil
}

func GetMonthStat(
	ctx context.Context,
	db *sql.DB,
	userId uuid.UUID,
	targetDate time.Time,
) ([]models.DailyStats, error) {
	var monthStat []models.DailyStats
	month := utils.GetMonthDates(targetDate)

	config, err := GetConfigByUser(ctx, db, userId)
	if err != nil {
		return monthStat, err
	}

	for _, d := range month {
		stat, err := calculateMood(ctx, db, userId, d, config)
		if err != nil {
			return monthStat, fmt.Errorf("error getting stat for %s: %v", d.Weekday(), err)
		}
		monthStat = append(monthStat, stat)
	}
	return monthStat, nil
}

func CalculateAvgInterval(
	ctx context.Context,
	db *sql.DB,
	userId uuid.UUID,
	activityType string,
	startTime time.Time,
	endTime time.Time,
) *int {
	activities, err := GetActivitiesByTypeTime(ctx, db, userId, activityType, startTime, endTime)
	if err != nil || len(activities) == 0 {
		return nil
	}

	avgInterval := new(int)
	intervalSum := 0
	for _, a := range activities {
		intervalSum += a.IntervalMinutes
	}
	// add the interval from the last activity to end time
	intervalSum += int(endTime.Sub(activities[0].Timestamp).Minutes())
	*avgInterval = intervalSum / (len(activities) + 1)

	return avgInterval
}
