-- 可选账号：邮箱 + 慢哈希密码，登录后可用 JWT 访问账号维度数据。
-- data_key 是账号内部的数据键，复用现有按 device_id 存储的进度/收藏/钱包/签到表；
-- bound_device_id 记录已归集的设备，唯一键保证一个设备最多绑定一个账号。
CREATE TABLE IF NOT EXISTS accounts (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    email VARCHAR(254) NOT NULL,
    password_hash VARCHAR(100) NOT NULL,
    data_key VARCHAR(64) NOT NULL,
    bound_device_id VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_accounts_email (email),
    UNIQUE KEY uk_accounts_data_key (data_key),
    UNIQUE KEY uk_accounts_bound_device (bound_device_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
