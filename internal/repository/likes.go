package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// LikeRepository 提供点赞数据访问。target_type 取值为 series 或 episode。
type LikeRepository struct {
	db *sql.DB
}

// NewLikeRepository 创建点赞仓储。
func NewLikeRepository(db *sql.DB) *LikeRepository {
	return &LikeRepository{db: db}
}

const addLikeSQL = `INSERT INTO likes (device_id, target_type, target_id)
VALUES (?, ?, ?)
ON DUPLICATE KEY UPDATE device_id = device_id`

// Add 幂等点赞。
func (r *LikeRepository) Add(ctx context.Context, deviceID, targetType string, targetID uint64) error {
	if _, err := r.db.ExecContext(ctx, addLikeSQL, deviceID, targetType, targetID); err != nil {
		return fmt.Errorf("add like: %w", err)
	}
	return nil
}

// Delete 取消点赞；未点赞时同样返回 nil，保证幂等。
func (r *LikeRepository) Delete(ctx context.Context, deviceID, targetType string, targetID uint64) error {
	if _, err := r.db.ExecContext(ctx,
		"DELETE FROM likes WHERE device_id = ? AND target_type = ? AND target_id = ?",
		deviceID, targetType, targetID); err != nil {
		return fmt.Errorf("delete like: %w", err)
	}
	return nil
}

// Count 返回单个目标的点赞总数。
func (r *LikeRepository) Count(ctx context.Context, targetType string, targetID uint64) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM likes WHERE target_type = ? AND target_id = ?",
		targetType, targetID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count likes: %w", err)
	}
	return count, nil
}

// Counts 批量返回点赞总数，未出现的 id 补 0。
func (r *LikeRepository) Counts(ctx context.Context, targetType string, ids []uint64) (map[uint64]int64, error) {
	counts := make(map[uint64]int64, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, targetType)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
		counts[id] = 0
	}
	query := "SELECT target_id, COUNT(*) FROM likes WHERE target_type = ? AND target_id IN (" +
		strings.Join(placeholders, ",") + ") GROUP BY target_id"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("count likes batch: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var targetID uint64
		var count int64
		if err := rows.Scan(&targetID, &count); err != nil {
			return nil, fmt.Errorf("scan like count: %w", err)
		}
		counts[targetID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate like counts: %w", err)
	}
	return counts, nil
}
