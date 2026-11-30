package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// WatchProgress 对应 watch_progress 表的一行。
type WatchProgress struct {
	ID          uint64
	DeviceID    string
	SeriesID    uint64
	EpisodeID   uint64
	PositionSec int
	DurationSec int
	UpdatedAt   time.Time
}

// ProgressRepository 提供观看进度的数据访问。
type ProgressRepository struct {
	db *sql.DB
}

// NewProgressRepository 创建观看进度仓储。
func NewProgressRepository(db *sql.DB) *ProgressRepository {
	return &ProgressRepository{db: db}
}

const progressColumns = `id, device_id, series_id, episode_id, position_sec, duration_sec, updated_at`

const upsertProgressSQL = `INSERT INTO watch_progress (device_id, series_id, episode_id, position_sec, duration_sec)
VALUES (?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE
    episode_id = VALUES(episode_id),
    position_sec = VALUES(position_sec),
    duration_sec = VALUES(duration_sec),
    updated_at = CURRENT_TIMESTAMP(3)`

// Upsert 按 device_id + series_id 写入进度：存在则覆盖为最新一次上报，并返回落库结果。
func (r *ProgressRepository) Upsert(ctx context.Context, p WatchProgress) (WatchProgress, error) {
	if _, err := r.db.ExecContext(ctx, upsertProgressSQL,
		p.DeviceID, p.SeriesID, p.EpisodeID, p.PositionSec, p.DurationSec); err != nil {
		return WatchProgress{}, fmt.Errorf("upsert progress: %w", err)
	}

	row := r.db.QueryRowContext(ctx,
		"SELECT "+progressColumns+" FROM watch_progress WHERE device_id = ? AND series_id = ?",
		p.DeviceID, p.SeriesID)
	var saved WatchProgress
	if err := row.Scan(
		&saved.ID,
		&saved.DeviceID,
		&saved.SeriesID,
		&saved.EpisodeID,
		&saved.PositionSec,
		&saved.DurationSec,
		&saved.UpdatedAt,
	); err != nil {
		return WatchProgress{}, fmt.Errorf("get progress after upsert: %w", err)
	}
	return saved, nil
}

// ListByDevice 按更新时间倒序分页查询某设备的观看历史。
func (r *ProgressRepository) ListByDevice(ctx context.Context, deviceID string, page, pageSize int) ([]WatchProgress, int64, error) {
	var total int64
	if err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM watch_progress WHERE device_id = ?", deviceID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count progress: %w", err)
	}

	query := "SELECT " + progressColumns + " FROM watch_progress WHERE device_id = ? " +
		"ORDER BY updated_at DESC, id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, query, deviceID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("list progress: %w", err)
	}
	defer rows.Close()

	items := make([]WatchProgress, 0, pageSize)
	for rows.Next() {
		var item WatchProgress
		if err := rows.Scan(
			&item.ID,
			&item.DeviceID,
			&item.SeriesID,
			&item.EpisodeID,
			&item.PositionSec,
			&item.DurationSec,
			&item.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan progress: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate progress: %w", err)
	}
	return items, total, nil
}
