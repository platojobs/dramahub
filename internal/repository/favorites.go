package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Favorite 对应 favorites 表的一行。
type Favorite struct {
	ID        uint64
	DeviceID  string
	SeriesID  uint64
	CreatedAt time.Time
}

// FavoriteRepository 提供追剧收藏的数据访问。
type FavoriteRepository struct {
	db *sql.DB
}

// NewFavoriteRepository 创建收藏仓储。
func NewFavoriteRepository(db *sql.DB) *FavoriteRepository {
	return &FavoriteRepository{db: db}
}

const favoriteColumns = `id, device_id, series_id, created_at`

const addFavoriteSQL = `INSERT INTO favorites (device_id, series_id)
VALUES (?, ?)
ON DUPLICATE KEY UPDATE device_id = device_id`

// Add 幂等收藏：已存在时保留首次收藏时间，并返回落库记录。
func (r *FavoriteRepository) Add(ctx context.Context, deviceID string, seriesID uint64) (Favorite, error) {
	if _, err := r.db.ExecContext(ctx, addFavoriteSQL, deviceID, seriesID); err != nil {
		return Favorite{}, fmt.Errorf("add favorite: %w", err)
	}

	row := r.db.QueryRowContext(ctx,
		"SELECT "+favoriteColumns+" FROM favorites WHERE device_id = ? AND series_id = ?",
		deviceID, seriesID)
	var saved Favorite
	if err := row.Scan(&saved.ID, &saved.DeviceID, &saved.SeriesID, &saved.CreatedAt); err != nil {
		return Favorite{}, fmt.Errorf("get favorite after add: %w", err)
	}
	return saved, nil
}

// Delete 取消收藏；不存在时同样返回 nil，保证幂等。
func (r *FavoriteRepository) Delete(ctx context.Context, deviceID string, seriesID uint64) error {
	if _, err := r.db.ExecContext(ctx,
		"DELETE FROM favorites WHERE device_id = ? AND series_id = ?", deviceID, seriesID); err != nil {
		return fmt.Errorf("delete favorite: %w", err)
	}
	return nil
}

// ListByDevice 按收藏时间倒序分页返回某设备的收藏。
func (r *FavoriteRepository) ListByDevice(ctx context.Context, deviceID string, page, pageSize int) ([]Favorite, int64, error) {
	var total int64
	if err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM favorites WHERE device_id = ?", deviceID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count favorites: %w", err)
	}

	query := "SELECT " + favoriteColumns + " FROM favorites WHERE device_id = ? " +
		"ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, query, deviceID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("list favorites: %w", err)
	}
	defer rows.Close()

	items := make([]Favorite, 0, pageSize)
	for rows.Next() {
		var item Favorite
		if err := rows.Scan(&item.ID, &item.DeviceID, &item.SeriesID, &item.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan favorite: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate favorites: %w", err)
	}
	return items, total, nil
}
