-- 样例内容，可重复执行；播放地址指向本服务 /media 静态目录（文件由 make media 生成，不纳入版本控制）。
INSERT INTO series (title, cover_url, description, status, category)
SELECT 'The Last Tide', 'https://cdn.example.com/covers/last-tide.jpg', '一座海边小镇隐藏着几十年前的秘密。', 'published', 'drama'
WHERE NOT EXISTS (SELECT 1 FROM series WHERE title = 'The Last Tide');

INSERT INTO series (title, cover_url, description, status, category)
SELECT 'Orbit Nine', 'https://cdn.example.com/covers/orbit-nine.jpg', '九号空间站的最后一次轮换任务。', 'published', 'sci-fi'
WHERE NOT EXISTS (SELECT 1 FROM series WHERE title = 'Orbit Nine');

INSERT INTO episodes (series_id, episode_number, title, duration_seconds, play_url, is_locked)
SELECT s.id, 1, '潮水回来了', 1420, '/media/last-tide/1.mp4', 0
FROM series s
WHERE s.title = 'The Last Tide'
  AND NOT EXISTS (SELECT 1 FROM episodes e WHERE e.series_id = s.id AND e.episode_number = 1);

INSERT INTO episodes (series_id, episode_number, title, duration_seconds, play_url, is_locked)
SELECT s.id, 2, '暗流', 1380, '/media/last-tide/2.mp4', 1
FROM series s
WHERE s.title = 'The Last Tide'
  AND NOT EXISTS (SELECT 1 FROM episodes e WHERE e.series_id = s.id AND e.episode_number = 2);

UPDATE episodes e
JOIN series s ON e.series_id = s.id
SET e.play_url = CASE e.episode_number
    WHEN 1 THEN '/media/last-tide/1.mp4'
    WHEN 2 THEN '/media/last-tide/2.mp4'
    ELSE e.play_url
END
WHERE s.title = 'The Last Tide' AND e.episode_number IN (1, 2);
