package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrEmailExists 表示邮箱已被注册。
	ErrEmailExists = errors.New("email already exists")
	// ErrDeviceBound 表示该设备已绑定到其他账号。
	ErrDeviceBound = errors.New("device already bound")
)

// Account 对应 accounts 表的一行。
// DataKey 是账号在 watch_progress/favorites/wallets/checkins 中使用的数据键。
type Account struct {
	ID            uint64
	Email         string
	PasswordHash  string
	DataKey       string
	BoundDeviceID string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// AccountsRepository 提供账号与设备归集的数据访问。
type AccountsRepository struct {
	db *sql.DB
}

// NewAccountsRepository 创建账号仓储。
func NewAccountsRepository(db *sql.DB) *AccountsRepository {
	return &AccountsRepository{db: db}
}

const accountColumns = `id, email, password_hash, data_key, bound_device_id, created_at, updated_at`

// Create 写入新账号，邮箱重复时返回 ErrEmailExists。
func (r *AccountsRepository) Create(ctx context.Context, email, passwordHash, dataKey string) (Account, error) {
	result, err := r.db.ExecContext(ctx,
		"INSERT INTO accounts (email, password_hash, data_key) VALUES (?, ?, ?)",
		email, passwordHash, dataKey)
	if err != nil {
		if isDuplicateKey(err) {
			return Account{}, ErrEmailExists
		}
		return Account{}, fmt.Errorf("create account: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Account{}, fmt.Errorf("get account id: %w", err)
	}
	return r.GetByID(ctx, uint64(id))
}

// GetByEmail 按邮箱查询账号；不存在时返回 ErrNotFound。
func (r *AccountsRepository) GetByEmail(ctx context.Context, email string) (Account, error) {
	return scanAccount(r.db.QueryRowContext(ctx,
		"SELECT "+accountColumns+" FROM accounts WHERE email = ?", email))
}

// GetByID 按主键查询账号；不存在时返回 ErrNotFound。
func (r *AccountsRepository) GetByID(ctx context.Context, id uint64) (Account, error) {
	return scanAccount(r.db.QueryRowContext(ctx,
		"SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
}

// BindDevice 把设备已有的进度、收藏、钱包余额与签到记录并入账号数据键。
// 同一设备重复绑定幂等（不重复累加余额）；设备已绑定其他账号时返回 ErrDeviceBound。
func (r *AccountsRepository) BindDevice(ctx context.Context, accountID uint64, deviceID string) (Account, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("begin bind device: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	account, err := scanAccount(tx.QueryRowContext(ctx,
		"SELECT "+accountColumns+" FROM accounts WHERE id = ? FOR UPDATE", accountID))
	if err != nil {
		return Account{}, err
	}
	if account.BoundDeviceID != "" {
		if account.BoundDeviceID == deviceID {
			return account, nil
		}
		return Account{}, ErrDeviceBound
	}

	dataKey := account.DataKey
	// 进度：账号数据键下不存在同剧集记录，这里的 ON DUPLICATE 仅防御性处理。
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO watch_progress (device_id, series_id, episode_id, position_sec, duration_sec, updated_at)
		 SELECT ?, series_id, episode_id, position_sec, duration_sec, updated_at
		 FROM watch_progress WHERE device_id = ?
		 ON DUPLICATE KEY UPDATE
		     episode_id = VALUES(episode_id),
		     position_sec = VALUES(position_sec),
		     duration_sec = VALUES(duration_sec),
		     updated_at = VALUES(updated_at)`,
		dataKey, deviceID); err != nil {
		return Account{}, fmt.Errorf("move progress: %w", err)
	}

	// 收藏：保留首次收藏时间，重复剧集忽略。
	if _, err := tx.ExecContext(ctx,
		`INSERT IGNORE INTO favorites (device_id, series_id, created_at)
		 SELECT ?, series_id, created_at FROM favorites WHERE device_id = ?`,
		dataKey, deviceID); err != nil {
		return Account{}, fmt.Errorf("move favorites: %w", err)
	}

	// 钱包余额：设备无钱包时按 0 处理；账号钱包已存在时累加。
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO wallets (device_id, balance)
		 SELECT ?, COALESCE(MAX(balance), 0) FROM wallets WHERE device_id = ?
		 ON DUPLICATE KEY UPDATE balance = balance + VALUES(balance)`,
		dataKey, deviceID); err != nil {
		return Account{}, fmt.Errorf("move wallet: %w", err)
	}

	// 签到记录依赖 wallets 外键，必须在上一步之后复制。
	if _, err := tx.ExecContext(ctx,
		`INSERT IGNORE INTO checkins (device_id, checkin_date, streak, reward, created_at)
		 SELECT ?, checkin_date, streak, reward, created_at FROM checkins WHERE device_id = ?`,
		dataKey, deviceID); err != nil {
		return Account{}, fmt.Errorf("move checkins: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		"UPDATE accounts SET bound_device_id = ? WHERE id = ?", deviceID, accountID); err != nil {
		if isDuplicateKey(err) {
			return Account{}, ErrDeviceBound
		}
		return Account{}, fmt.Errorf("update bound device: %w", err)
	}

	account.BoundDeviceID = deviceID
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("commit bind device: %w", err)
	}
	return account, nil
}

func scanAccount(row *sql.Row) (Account, error) {
	var account Account
	var bound sql.NullString
	err := row.Scan(
		&account.ID,
		&account.Email,
		&account.PasswordHash,
		&account.DataKey,
		&bound,
		&account.CreatedAt,
		&account.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("scan account: %w", err)
	}
	if bound.Valid {
		account.BoundDeviceID = bound.String
	}
	return account, nil
}
