-- 评论表
CREATE TABLE IF NOT EXISTS `comments` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `create_time` datetime(3) DEFAULT NULL COMMENT '创建时间',
  `update_time` datetime(3) DEFAULT NULL COMMENT '更新时间',
  `deleted` datetime(3) DEFAULT NULL COMMENT '删除时间，空表示未删除',
  `post_id` bigint(20) unsigned NOT NULL,
  `user_id` bigint(20) unsigned NOT NULL,
  `content` text COLLATE utf8mb4_unicode_ci NOT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_comments_deleted` (`deleted`),
  KEY `idx_comments_post_id` (`post_id`),
  KEY `idx_comments_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 点赞表
CREATE TABLE IF NOT EXISTS `post_likes` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `create_time` datetime(3) DEFAULT NULL COMMENT '创建时间',
  `update_time` datetime(3) DEFAULT NULL COMMENT '更新时间',
  `post_id` bigint(20) unsigned NOT NULL,
  `user_id` bigint(20) unsigned NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_like_user_post` (`post_id`,`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 帖子表
CREATE TABLE IF NOT EXISTS `posts` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `create_time` datetime(3) DEFAULT NULL COMMENT '创建时间',
  `update_time` datetime(3) DEFAULT NULL COMMENT '更新时间',
  `deleted` datetime(3) DEFAULT NULL COMMENT '删除时间，空表示未删除',
  `user_id` bigint(20) unsigned NOT NULL,
  `title` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `content` text COLLATE utf8mb4_unicode_ci NOT NULL,
  `visible` tinyint(4) NOT NULL COMMENT '可见性状态，1所有人可见，0仅自己可见',
  `pinned_until` datetime(3) DEFAULT NULL COMMENT '置顶到期时间',
  PRIMARY KEY (`id`),
  KEY `idx_posts_deleted` (`deleted`),
  KEY `idx_posts_user_id` (`user_id`),
  KEY `idx_posts_pinned_until` (`pinned_until`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 用户信息表
CREATE TABLE IF NOT EXISTS `users` (
  `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `create_time` datetime(3) DEFAULT NULL COMMENT '创建时间',
  `update_time` datetime(3) DEFAULT NULL COMMENT '更新时间',
  `deleted` datetime(3) DEFAULT NULL COMMENT '删除时间，空表示未删除',
  `username` varchar(64) COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '用户名',
  `password` varchar(255) COLLATE utf8mb4_unicode_ci NOT NULL,
  `nickname` varchar(64) COLLATE utf8mb4_unicode_ci DEFAULT NULL COMMENT '用户昵称',
  `status` tinyint(4) DEFAULT 1 COMMENT '用户状态，1:正常，0禁言',
  `introduction` varchar(1024) COLLATE utf8mb4_unicode_ci DEFAULT NULL COMMENT '个人介绍',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_users_username` (`username`),
  KEY `idx_users_deleted` (`deleted`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 邀请码表
CREATE TABLE IF NOT EXISTS `invitations` (
  `id` BIGINT UNSIGNED AUTO_INCREMENT COMMENT '主键ID',
  `create_time` DATETIME(3) NULL COMMENT '创建时间',
  `update_time` DATETIME(3) NULL COMMENT '更新时间',
  `code` CHAR(6) NOT NULL COMMENT '邀请码',
  `creator_id` BIGINT UNSIGNED NOT NULL COMMENT '创建用户ID',
  `used_by` BIGINT UNSIGNED NULL COMMENT '使用用户ID',
  `used_at` DATETIME(3) NULL COMMENT '使用时间',
  PRIMARY KEY (`id`),
  UNIQUE INDEX `idx_invitations_code` (`code`),
  INDEX `idx_invitations_creator_id` (`creator_id`),
  UNIQUE INDEX `idx_invitations_used_by` (`used_by`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- 给用户表增加注册时使用的邀请码
ALTER TABLE `users` ADD COLUMN IF NOT EXISTS `invite_code` CHAR(6) NULL COMMENT '注册时使用的邀请码' AFTER `introduction`;

-- 给用户邀请码增加唯一索引
ALTER TABLE `users` ADD UNIQUE INDEX IF NOT EXISTS `idx_users_invite_code` (`invite_code`);

-- 给用户表增加头像链接及独立修改时间；空链接恢复默认头像
ALTER TABLE `users` ADD COLUMN IF NOT EXISTS `avatar_url` VARCHAR(2048) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL COMMENT '头像图片链接' AFTER `introduction`;
ALTER TABLE `users` ADD COLUMN IF NOT EXISTS `avatar_updated_at` DATETIME(3) NULL COMMENT '头像最后修改时间' AFTER `avatar_url`;

-- 密码重置时递增会话版本，使旧 JWT 立即失效
ALTER TABLE `users` ADD COLUMN IF NOT EXISTS `session_version` BIGINT(20) UNSIGNED NOT NULL DEFAULT 0 COMMENT '会话版本' AFTER `password`;

-- 用户留言表
CREATE TABLE IF NOT EXISTS `messages` (
  `id` BIGINT(20) UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `create_time` DATETIME(3) DEFAULT NULL COMMENT '创建时间',
  `update_time` DATETIME(3) DEFAULT NULL COMMENT '更新时间',
  `deleted` DATETIME(3) DEFAULT NULL COMMENT '删除时间，空表示未删除',
  `user_id` BIGINT(20) UNSIGNED NOT NULL COMMENT '留言用户ID',
  `content` TEXT COLLATE utf8mb4_unicode_ci NOT NULL COMMENT '留言内容',
  PRIMARY KEY (`id`),
  KEY `idx_messages_user_deleted_created` (`user_id`, `deleted`, `create_time`, `id`),
  KEY `idx_messages_deleted_created` (`deleted`, `create_time`, `id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;


-- 同帖有效评论按创建时间与 ID 排序，用于分页和定位。
ALTER TABLE `comments` ADD INDEX IF NOT EXISTS `idx_comments_post_deleted_created` (`post_id`, `deleted`, `create_time`, `id`);

ALTER TABLE `comments` ADD COLUMN IF NOT EXISTS `reply_to_comment_id` bigint(20) unsigned DEFAULT NULL COMMENT '回复目标评论ID';

-- 每条直接回复只通知一次，按接收人分页及统计未读数量。
CREATE TABLE IF NOT EXISTS `reply_notifications` (
  `id` BIGINT(20) UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `recipient_id` BIGINT(20) UNSIGNED NOT NULL COMMENT '接收用户ID',
  `post_id` BIGINT(20) UNSIGNED NOT NULL COMMENT '帖子ID',
  `reply_comment_id` BIGINT(20) UNSIGNED NOT NULL COMMENT '触发通知的回复评论ID',
  `create_time` DATETIME(3) NOT NULL COMMENT '创建时间',
  `read_at` DATETIME(3) DEFAULT NULL COMMENT '已读时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_reply_notifications_comment` (`reply_comment_id`),
  KEY `idx_reply_notifications_recipient_id` (`recipient_id`, `id`),
  KEY `idx_reply_notifications_unread` (`recipient_id`, `read_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE `users` ADD COLUMN IF NOT EXISTS `email` VARCHAR(254) CHARACTER SET ascii COLLATE ascii_bin NULL;
ALTER TABLE `users` ADD COLUMN IF NOT EXISTS `email_verified_at` DATETIME(3) NULL;
ALTER TABLE `users` ADD UNIQUE INDEX IF NOT EXISTS `uk_users_email` (`email`);

-- No allocation is made by a release. The operator provisions the singleton
-- after reconciling the DirectMail account's remaining free quota.
CREATE TABLE IF NOT EXISTS `email_send_budgets` (
  `id` TINYINT UNSIGNED NOT NULL,
  `total_remaining` BIGINT UNSIGNED NOT NULL DEFAULT 0,
  `budget_date` CHAR(10) NOT NULL DEFAULT '',
  `daily_limit` INT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=ascii COLLATE=ascii_bin;

CREATE TABLE IF NOT EXISTS `email_deliveries` (
  `id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  `request_id` VARCHAR(64) NOT NULL,
  `flow_key` CHAR(64) NOT NULL,
  `email_key` CHAR(64) NOT NULL,
  `ip_key` CHAR(64) NOT NULL,
  `state` VARCHAR(12) NOT NULL,
  `provider_id` VARCHAR(128) NOT NULL DEFAULT '',
  `created_at` DATETIME(3) NOT NULL,
  `consumed_at` DATETIME(3) NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_email_deliveries_request_id` (`request_id`),
  KEY `idx_delivery_flow` (`flow_key`, `state`, `id`),
  KEY `idx_delivery_email` (`email_key`, `created_at`),
  KEY `idx_delivery_ip` (`ip_key`, `created_at`),
  KEY `idx_delivery_day` (`created_at`, `state`)
) ENGINE=InnoDB DEFAULT CHARSET=ascii COLLATE=ascii_bin;

-- end check
SELECT 'FULL_DDL_OK' AS status;
