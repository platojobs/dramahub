-- 评论：顶层评论 parent_id 为空，一级回复指向顶层评论；可重复执行。
CREATE TABLE IF NOT EXISTS comments (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    series_id BIGINT UNSIGNED NOT NULL,
    episode_id BIGINT UNSIGNED NULL,
    device_id VARCHAR(64) NOT NULL,
    parent_id BIGINT UNSIGNED NULL,
    content VARCHAR(500) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_comments_series_parent_created (series_id, parent_id, created_at),
    KEY idx_comments_parent_created (parent_id, created_at),
    CONSTRAINT fk_comments_series FOREIGN KEY (series_id) REFERENCES series (id) ON DELETE CASCADE,
    CONSTRAINT fk_comments_episode FOREIGN KEY (episode_id) REFERENCES episodes (id) ON DELETE CASCADE,
    CONSTRAINT fk_comments_parent FOREIGN KEY (parent_id) REFERENCES comments (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
