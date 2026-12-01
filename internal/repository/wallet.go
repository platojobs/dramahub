package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
)

// checkinLocation 固定东八区，避免容器缺少 tzdata。
var checkinLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

// CheckinRecord 是一条签到记录。
type CheckinRecord struct {
	Date      string
	Streak    int
	Reward    int
	CreatedAt time.Time
}

// CheckinResult 是签到结果。
type CheckinResult struct {
	CheckinRecord
	Balance int64
	Already bool
}

// WalletRepository 提供钱包与每日签到的数据访问。
type WalletRepository struct {
	db *sql.DB
}

// NewWalletRepository 创建钱包仓储。
func NewWalletRepository(db *sql.DB) *WalletRepository {
	return &WalletRepository{db: db}
}

// CheckinReward 返回连续第 streak 天的金币奖励：10、15、20…每多一天 +5，上限 50。
func CheckinReward(streak int) int {
	if streak < 1 {
		return 0
	}
	reward := 10 + 5*(streak-1)
	if reward > 50 {
		reward = 50
	}
	return reward
}

// CheckIn 以事务完成签到入账：同日重复返回 Already=true 且不入账；
// 并发重复由 (device_id, checkin_date) 唯一键兜底，只有一次入账。
func (r *WalletRepository) CheckIn(ctx context.Context, deviceID string, now time.Time) (CheckinResult, error) {
	local := now.In(checkinLocation)
	day := local.Format("2006-01-02")
	yesterday := local.AddDate(0, 0, -1).Format("2006-01-02")

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return CheckinResult{}, fmt.Errorf("begin checkin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO wallets (device_id, balance) VALUES (?, 0) ON DUPLICATE KEY UPDATE device_id = device_id",
		deviceID); err != nil {
		return CheckinResult{}, fmt.Errorf("ensure wallet: %w", err)
	}

	var lastDate string
	var lastStreak int
	err = tx.QueryRowContext(ctx,
		"SELECT DATE_FORMAT(checkin_date, '%Y-%m-%d'), streak FROM checkins WHERE device_id = ? "+
			"ORDER BY checkin_date DESC LIMIT 1", deviceID).Scan(&lastDate, &lastStreak)
	hasLast := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return CheckinResult{}, fmt.Errorf("get last checkin: %w", err)
	}

	if hasLast && lastDate == day {
		result, err := readCheckin(ctx, tx, deviceID, day)
		if err != nil {
			return CheckinResult{}, err
		}
		result.Already = true
		result.Reward = 0
		if err := tx.Commit(); err != nil {
			return CheckinResult{}, fmt.Errorf("commit repeat checkin: %w", err)
		}
		return result, nil
	}

	streak := 1
	if hasLast && lastDate == yesterday {
		streak = lastStreak + 1
	}
	reward := CheckinReward(streak)

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO checkins (device_id, checkin_date, streak, reward) VALUES (?, ?, ?, ?)",
		deviceID, day, streak, reward); err != nil {
		// 并发下另一请求已插入：按「今日已签到」返回，不再入账。
		if isDuplicateKey(err) {
			result, readErr := readCheckin(ctx, tx, deviceID, day)
			if readErr != nil {
				return CheckinResult{}, readErr
			}
			result.Already = true
			result.Reward = 0
			if commitErr := tx.Commit(); commitErr != nil {
				return CheckinResult{}, fmt.Errorf("commit concurrent checkin: %w", commitErr)
			}
			return result, nil
		}
		return CheckinResult{}, fmt.Errorf("insert checkin: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		"UPDATE wallets SET balance = balance + ? WHERE device_id = ?", reward, deviceID); err != nil {
		return CheckinResult{}, fmt.Errorf("update wallet: %w", err)
	}

	result, err := readCheckin(ctx, tx, deviceID, day)
	if err != nil {
		return CheckinResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return CheckinResult{}, fmt.Errorf("commit checkin: %w", err)
	}
	return result, nil
}

// Summary 返回钱包余额与最近 limit 条签到记录。
func (r *WalletRepository) Summary(ctx context.Context, deviceID string, limit int) (int64, []CheckinRecord, error) {
	var balance int64
	err := r.db.QueryRowContext(ctx, "SELECT balance FROM wallets WHERE device_id = ?", deviceID).Scan(&balance)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, fmt.Errorf("get wallet: %w", err)
	}

	rows, err := r.db.QueryContext(ctx,
		"SELECT DATE_FORMAT(checkin_date, '%Y-%m-%d'), streak, reward, created_at FROM checkins "+
			"WHERE device_id = ? ORDER BY checkin_date DESC LIMIT ?", deviceID, limit)
	if err != nil {
		return 0, nil, fmt.Errorf("list checkins: %w", err)
	}
	defer rows.Close()

	records := make([]CheckinRecord, 0, limit)
	for rows.Next() {
		var record CheckinRecord
		if err := rows.Scan(&record.Date, &record.Streak, &record.Reward, &record.CreatedAt); err != nil {
			return 0, nil, fmt.Errorf("scan checkin: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, fmt.Errorf("iterate checkins: %w", err)
	}
	return balance, records, nil
}

// readCheckin 使用加锁读，确保并发下读到其他事务刚提交的签到与余额。
func readCheckin(ctx context.Context, tx *sql.Tx, deviceID, day string) (CheckinResult, error) {
	var result CheckinResult
	if err := tx.QueryRowContext(ctx,
		"SELECT DATE_FORMAT(checkin_date, '%Y-%m-%d'), streak, reward, created_at FROM checkins "+
			"WHERE device_id = ? AND checkin_date = ? FOR UPDATE", deviceID, day).
		Scan(&result.Date, &result.Streak, &result.Reward, &result.CreatedAt); err != nil {
		return CheckinResult{}, fmt.Errorf("read today checkin: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		"SELECT balance FROM wallets WHERE device_id = ? FOR UPDATE", deviceID).Scan(&result.Balance); err != nil {
		return CheckinResult{}, fmt.Errorf("read wallet balance: %w", err)
	}
	return result, nil
}

func isDuplicateKey(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}
