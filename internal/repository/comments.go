package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Comment 对应 comments 表的一行。
type Comment struct {
	ID        uint64
	SeriesID  uint64
	EpisodeID *uint64
	DeviceID  string
	ParentID  *uint64
	Content   string
	CreatedAt time.Time
}

// CommentRepository 提供评论的数据访问。
type CommentRepository struct {
	db *sql.DB
}

// NewCommentRepository 创建评论仓储。
func NewCommentRepository(db *sql.DB) *CommentRepository {
	return &CommentRepository{db: db}
}

const commentColumns = `id, series_id, episode_id, device_id, parent_id, content, created_at`

// Create 写入评论；episode_id 与 parent_id 可为空。
func (r *CommentRepository) Create(ctx context.Context, c Comment) (Comment, error) {
	result, err := r.db.ExecContext(ctx,
		`INSERT INTO comments (series_id, episode_id, device_id, parent_id, content) VALUES (?, ?, ?, ?, ?)`,
		c.SeriesID, nullableID(c.EpisodeID), c.DeviceID, nullableID(c.ParentID), c.Content)
	if err != nil {
		return Comment{}, fmt.Errorf("create comment: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Comment{}, fmt.Errorf("create comment id: %w", err)
	}
	return r.GetByID(ctx, uint64(id))
}

// GetByID 查询单条评论；不存在时返回 ErrNotFound。
func (r *CommentRepository) GetByID(ctx context.Context, id uint64) (Comment, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+commentColumns+" FROM comments WHERE id = ?", id)
	comment, err := scanComment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Comment{}, ErrNotFound
	}
	if err != nil {
		return Comment{}, fmt.Errorf("get comment %d: %w", id, err)
	}
	return comment, nil
}

// DeleteByOwner 仅删除属于 device_id 的评论；返回是否真的删除。
func (r *CommentRepository) DeleteByOwner(ctx context.Context, id uint64, deviceID string) (bool, error) {
	result, err := r.db.ExecContext(ctx, "DELETE FROM comments WHERE id = ? AND device_id = ?", id, deviceID)
	if err != nil {
		return false, fmt.Errorf("delete comment %d: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete comment affected: %w", err)
	}
	return affected > 0, nil
}

// ListTopLevel 按时间倒序分页查询某剧集的顶层评论。
func (r *CommentRepository) ListTopLevel(ctx context.Context, seriesID uint64, page, pageSize int) ([]Comment, int64, error) {
	var total int64
	if err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM comments WHERE series_id = ? AND parent_id IS NULL", seriesID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count comments: %w", err)
	}

	query := "SELECT " + commentColumns + " FROM comments WHERE series_id = ? AND parent_id IS NULL " +
		"ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
	rows, err := r.db.QueryContext(ctx, query, seriesID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("list comments: %w", err)
	}
	defer rows.Close()

	items := make([]Comment, 0, pageSize)
	for rows.Next() {
		item, err := scanComment(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan comment: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate comments: %w", err)
	}
	return items, total, nil
}

// ReplyCounts 返回每个父评论的一级回复数量。
func (r *CommentRepository) ReplyCounts(ctx context.Context, parentIDs []uint64) (map[uint64]int64, error) {
	counts := make(map[uint64]int64, len(parentIDs))
	if len(parentIDs) == 0 {
		return counts, nil
	}

	placeholders := make([]string, len(parentIDs))
	args := make([]any, len(parentIDs))
	for i, id := range parentIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	query := "SELECT parent_id, COUNT(*) FROM comments WHERE parent_id IN (" + strings.Join(placeholders, ",") + ") GROUP BY parent_id"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("count replies: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var parentID uint64
		var count int64
		if err := rows.Scan(&parentID, &count); err != nil {
			return nil, fmt.Errorf("scan reply count: %w", err)
		}
		counts[parentID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate reply counts: %w", err)
	}
	return counts, nil
}

// ListReplies 返回每个父评论最早的 limit 条回复，按 created_at 升序。
func (r *CommentRepository) ListReplies(ctx context.Context, parentIDs []uint64, limit int) (map[uint64][]Comment, error) {
	replies := make(map[uint64][]Comment, len(parentIDs))
	if len(parentIDs) == 0 || limit <= 0 {
		return replies, nil
	}

	placeholders := make([]string, len(parentIDs))
	args := make([]any, 0, len(parentIDs)+1)
	for i, id := range parentIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, limit)
	query := `SELECT ` + commentColumns + ` FROM (
    SELECT c.*, ROW_NUMBER() OVER (PARTITION BY parent_id ORDER BY created_at ASC, id ASC) AS rn
    FROM comments c WHERE c.parent_id IN (` + strings.Join(placeholders, ",") + `)
) t WHERE rn <= ? ORDER BY parent_id ASC, created_at ASC, id ASC`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list replies: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		item, err := scanComment(rows)
		if err != nil {
			return nil, fmt.Errorf("scan reply: %w", err)
		}
		if item.ParentID != nil {
			replies[*item.ParentID] = append(replies[*item.ParentID], item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate replies: %w", err)
	}
	return replies, nil
}

func scanComment(scanner rowScanner) (Comment, error) {
	var c Comment
	var episodeID, parentID sql.NullInt64
	if err := scanner.Scan(
		&c.ID,
		&c.SeriesID,
		&episodeID,
		&c.DeviceID,
		&parentID,
		&c.Content,
		&c.CreatedAt,
	); err != nil {
		return Comment{}, err
	}
	if episodeID.Valid {
		id := uint64(episodeID.Int64)
		c.EpisodeID = &id
	}
	if parentID.Valid {
		id := uint64(parentID.Int64)
		c.ParentID = &id
	}
	return c, nil
}

func nullableID(id *uint64) any {
	if id == nil {
		return nil
	}
	return *id
}
