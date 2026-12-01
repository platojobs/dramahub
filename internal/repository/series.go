// Package repository 集中存放手写 SQL 与数据访问逻辑。
package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound 表示目标记录不存在。
var ErrNotFound = errors.New("record not found")

// Series 对应 series 表的一行。
type Series struct {
	ID          uint64
	Title       string
	CoverURL    string
	Description string
	Status      string
	Category    string
	LikeCount   int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Episode 对应 episodes 表的一行。
type Episode struct {
	ID              uint64
	SeriesID        uint64
	EpisodeNumber   int
	Title           string
	DurationSeconds int
	PlayURL         string
	IsLocked        bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ListFilter 是剧集列表的查询条件。
type ListFilter struct {
	Category string
	Query    string
	Page     int
	PageSize int
}

// CategoryCount 是分类及其剧集数量。
type CategoryCount struct {
	Category string
	Count    int64
}

// SeriesPage 是分页后的剧集列表。
type SeriesPage struct {
	Items []Series
	Total int64
}

// SeriesDetail 是剧集与其分集列表。
type SeriesDetail struct {
	Series
	Episodes []Episode
}

// SeriesRepository 提供剧集目录的数据访问。
type SeriesRepository struct {
	db *sql.DB
}

// NewSeriesRepository 创建剧集仓储。
func NewSeriesRepository(db *sql.DB) *SeriesRepository {
	return &SeriesRepository{db: db}
}

const (
	seriesColumns  = `id, title, cover_url, description, status, category, created_at, updated_at`
	episodeColumns = `id, series_id, episode_number, title, duration_seconds, play_url, is_locked, created_at, updated_at`

	// seriesLikeJoin 用一次聚合 join 带出点赞数，避免逐条查询。
	seriesLikeJoin = ` LEFT JOIN (SELECT target_id, COUNT(*) AS cnt FROM likes WHERE target_type = 'series' GROUP BY target_id) AS lc ON lc.target_id = series.id`
)

// List 按分类、关键词与分页查询剧集，并返回总数。
func (r *SeriesRepository) List(ctx context.Context, filter ListFilter) (SeriesPage, error) {
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 3)

	if filter.Category != "" {
		conditions = append(conditions, "category = ?")
		args = append(args, filter.Category)
	}
	if filter.Query != "" {
		pattern := likePattern(filter.Query)
		conditions = append(conditions, "(title LIKE ? ESCAPE '!' OR description LIKE ? ESCAPE '!')")
		args = append(args, pattern, pattern)
	}

	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM series"+where, args...).Scan(&total); err != nil {
		return SeriesPage{}, fmt.Errorf("count series: %w", err)
	}

	query := "SELECT " + seriesColumns + ", COALESCE(lc.cnt, 0) FROM series" + seriesLikeJoin + where +
		" ORDER BY id DESC LIMIT ? OFFSET ?"
	listArgs := append(append([]any{}, args...), filter.PageSize, (filter.Page-1)*filter.PageSize)

	rows, err := r.db.QueryContext(ctx, query, listArgs...)
	if err != nil {
		return SeriesPage{}, fmt.Errorf("list series: %w", err)
	}
	defer rows.Close()

	items := make([]Series, 0, filter.PageSize)
	for rows.Next() {
		item, err := scanSeries(rows)
		if err != nil {
			return SeriesPage{}, fmt.Errorf("scan series: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return SeriesPage{}, fmt.Errorf("iterate series: %w", err)
	}

	return SeriesPage{Items: items, Total: total}, nil
}

// Categories 统计每个非空分类下的剧集数量，按数量倒序、分类名升序返回。
func (r *SeriesRepository) Categories(ctx context.Context) ([]CategoryCount, error) {
	const query = "SELECT category, COUNT(*) FROM series WHERE category <> '' GROUP BY category ORDER BY COUNT(*) DESC, category ASC"
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("count categories: %w", err)
	}
	defer rows.Close()

	items := make([]CategoryCount, 0, 8)
	for rows.Next() {
		var item CategoryCount
		if err := rows.Scan(&item.Category, &item.Count); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate categories: %w", err)
	}
	return items, nil
}

// likePattern 把用户关键词转为安全的 LIKE 模式，转义 ! % _ 三个特殊字符。
func likePattern(keyword string) string {
	escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword)
	return "%" + escaped + "%"
}

// GetByID 查询单个剧集及其全部分集；不存在时返回 ErrNotFound。
func (r *SeriesRepository) GetByID(ctx context.Context, id uint64) (SeriesDetail, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+seriesColumns+
		", (SELECT COUNT(*) FROM likes l WHERE l.target_type = 'series' AND l.target_id = series.id)"+
		" FROM series WHERE id = ?", id)
	series, err := scanSeries(row)
	if errors.Is(err, sql.ErrNoRows) {
		return SeriesDetail{}, ErrNotFound
	}
	if err != nil {
		return SeriesDetail{}, fmt.Errorf("get series %d: %w", id, err)
	}

	episodes, err := r.listEpisodes(ctx, id)
	if err != nil {
		return SeriesDetail{}, err
	}
	return SeriesDetail{Series: series, Episodes: episodes}, nil
}

// GetEpisodeByID 查询单个分集；不存在时返回 ErrNotFound。
func (r *SeriesRepository) GetEpisodeByID(ctx context.Context, id uint64) (Episode, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+episodeColumns+" FROM episodes WHERE id = ?", id)
	episode, err := scanEpisode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Episode{}, ErrNotFound
	}
	if err != nil {
		return Episode{}, fmt.Errorf("get episode %d: %w", id, err)
	}
	return episode, nil
}

func (r *SeriesRepository) listEpisodes(ctx context.Context, seriesID uint64) ([]Episode, error) {
	query := "SELECT " + episodeColumns + " FROM episodes WHERE series_id = ? ORDER BY episode_number ASC"
	rows, err := r.db.QueryContext(ctx, query, seriesID)
	if err != nil {
		return nil, fmt.Errorf("list episodes of series %d: %w", seriesID, err)
	}
	defer rows.Close()

	items := make([]Episode, 0, 8)
	for rows.Next() {
		item, err := scanEpisode(rows)
		if err != nil {
			return nil, fmt.Errorf("scan episode: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate episodes: %w", err)
	}
	return items, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSeries(scanner rowScanner) (Series, error) {
	var s Series
	err := scanner.Scan(
		&s.ID,
		&s.Title,
		&s.CoverURL,
		&s.Description,
		&s.Status,
		&s.Category,
		&s.CreatedAt,
		&s.UpdatedAt,
		&s.LikeCount,
	)
	return s, err
}

func scanEpisode(scanner rowScanner) (Episode, error) {
	var e Episode
	err := scanner.Scan(
		&e.ID,
		&e.SeriesID,
		&e.EpisodeNumber,
		&e.Title,
		&e.DurationSeconds,
		&e.PlayURL,
		&e.IsLocked,
		&e.CreatedAt,
		&e.UpdatedAt,
	)
	return e, err
}
