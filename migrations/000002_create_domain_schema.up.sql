CREATE TABLE IF NOT EXISTS `user` (
    `user_id` BIGINT NOT NULL,
    `phone` VARCHAR(32) NULL,
    `email` VARCHAR(254) NULL,
    `password` VARCHAR(255) NOT NULL,
    `nickname` VARCHAR(128) NOT NULL,
    `avatar` VARCHAR(512) NULL,
    `gender` TINYINT NOT NULL DEFAULT 2,
    `description` TEXT NULL,
    `state` TINYINT NOT NULL DEFAULT 0,
    `role` TINYINT NOT NULL DEFAULT 0,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    `is_delete` TINYINT NOT NULL DEFAULT 0,
    PRIMARY KEY (`user_id`),
    UNIQUE KEY `uk_user_email` (`email`),
    UNIQUE KEY `uk_user_phone` (`phone`),
    KEY `idx_user_state` (`state`),
    KEY `idx_user_role` (`role`),
    KEY `idx_user_created` (`created_time`, `user_id`),
    CONSTRAINT `chk_user_gender` CHECK (`gender` IN (0, 1, 2)),
    CONSTRAINT `chk_user_state` CHECK (`state` IN (0, 1, 2)),
    CONSTRAINT `chk_user_delete` CHECK (`is_delete` IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `user_balance` (
    `user_id` BIGINT NOT NULL,
    `balance` BIGINT NOT NULL DEFAULT 0,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`user_id`),
    CONSTRAINT `chk_user_balance_nonnegative` CHECK (`balance` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `balance_log` (
    `balance_log_id` BIGINT NOT NULL,
    `user_id` BIGINT NOT NULL,
    `amount` BIGINT NOT NULL,
    `type` TINYINT NOT NULL,
    `related_id` BIGINT NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`balance_log_id`),
    KEY `idx_balance_log_user_created` (`user_id`, `created_time`, `balance_log_id`),
    KEY `idx_balance_log_related` (`related_id`),
    KEY `idx_balance_log_type_related` (`type`, `related_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `apply_friend` (
    `apply_friend_id` BIGINT NOT NULL,
    `sender_id` BIGINT NOT NULL,
    `receiver_id` BIGINT NOT NULL,
    `message` VARCHAR(255) NOT NULL DEFAULT '请求添加好友',
    `status` TINYINT NOT NULL DEFAULT 0,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`apply_friend_id`),
    UNIQUE KEY `uk_apply_friend_pair` (`sender_id`, `receiver_id`),
    KEY `idx_apply_friend_sender_status` (`sender_id`, `status`, `updated_time`),
    KEY `idx_apply_friend_receiver_status` (`receiver_id`, `status`, `updated_time`),
    CONSTRAINT `chk_apply_friend_not_self` CHECK (`sender_id` <> `receiver_id`),
    CONSTRAINT `chk_apply_friend_status` CHECK (`status` IN (0, 1, 2, 3, 4))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `friend` (
    `id` BIGINT NOT NULL AUTO_INCREMENT,
    `user_id` BIGINT NOT NULL,
    `friend_id` BIGINT NOT NULL,
    `status` TINYINT NOT NULL DEFAULT 0,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`id`),
    UNIQUE KEY `uk_friend_pair` (`user_id`, `friend_id`),
    KEY `idx_friend_reverse` (`friend_id`, `user_id`),
    KEY `idx_friend_user_status` (`user_id`, `status`, `friend_id`),
    CONSTRAINT `chk_friend_not_self` CHECK (`user_id` <> `friend_id`),
    CONSTRAINT `chk_friend_status` CHECK (`status` IN (0, 1, 2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `session` (
    `session_id` BIGINT NOT NULL,
    `name` VARCHAR(255) NOT NULL,
    `type` TINYINT NOT NULL,
    `status` TINYINT NOT NULL DEFAULT 0,
    `avatar` VARCHAR(512) NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`session_id`),
    KEY `idx_session_type_status` (`type`, `status`, `session_id`),
    CONSTRAINT `chk_session_type` CHECK (`type` IN (0, 1, 2)),
    CONSTRAINT `chk_session_status` CHECK (`status` IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `user_session` (
    `user_id` BIGINT NOT NULL,
    `session_id` BIGINT NOT NULL,
    `role` TINYINT NOT NULL,
    `status` TINYINT NOT NULL DEFAULT 0,
    `last_ack_message_id` BIGINT NOT NULL DEFAULT 0,
    `last_ack_time` DATETIME(3) NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`user_id`, `session_id`),
    KEY `idx_user_session_session_status` (`session_id`, `status`, `user_id`),
    KEY `idx_user_session_ack` (`user_id`, `session_id`, `last_ack_message_id`),
    CONSTRAINT `chk_user_session_role` CHECK (`role` IN (0, 1, 2)),
    CONSTRAINT `chk_user_session_status` CHECK (`status` IN (0, 1)),
    CONSTRAINT `chk_user_session_ack_nonnegative` CHECK (`last_ack_message_id` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `message` (
    `message_id` BIGINT NOT NULL,
    `sender_id` BIGINT NOT NULL,
    `session_id` BIGINT NOT NULL,
    `client_message_id` VARCHAR(64) NULL,
    `type` TINYINT NOT NULL,
    `content` TEXT NOT NULL,
    `reply_id` BIGINT NULL,
    `session_type` TINYINT NOT NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`message_id`),
    UNIQUE KEY `uk_message_sender_client` (`sender_id`, `client_message_id`),
    KEY `idx_message_session_cursor` (`session_id`, `created_time`, `message_id`),
    KEY `idx_message_sender_created` (`sender_id`, `created_time`, `message_id`),
    KEY `idx_message_reply` (`reply_id`, `message_id`),
    CONSTRAINT `chk_message_client_id` CHECK (`client_message_id` IS NULL OR CHAR_LENGTH(`client_message_id`) > 0),
    CONSTRAINT `chk_message_session_type` CHECK (`session_type` IN (0, 1, 2))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `system_notification` (
    `id` BIGINT NOT NULL,
    `message_id` VARCHAR(64) NOT NULL,
    `receiver_id` BIGINT NOT NULL,
    `type` INT NOT NULL,
    `content` JSON NOT NULL,
    `is_read` TINYINT NOT NULL DEFAULT 0,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`id`),
    UNIQUE KEY `uk_system_notification_message` (`message_id`),
    KEY `idx_system_notification_receiver_read` (`receiver_id`, `is_read`, `created_time`, `id`),
    CONSTRAINT `chk_system_notification_read` CHECK (`is_read` IN (0, 1))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `red_packet` (
    `red_packet_id` BIGINT NOT NULL,
    `sender_id` BIGINT NOT NULL,
    `session_id` BIGINT NOT NULL,
    `session_type` TINYINT NOT NULL,
    `red_packet_wrapper_text` VARCHAR(50) NOT NULL DEFAULT '恭喜发财，大吉大利',
    `red_packet_type` TINYINT NOT NULL,
    `total_amount` BIGINT NOT NULL,
    `total_count` INT NOT NULL,
    `received_amount` BIGINT NOT NULL DEFAULT 0,
    `received_count` INT NOT NULL DEFAULT 0,
    `refunded_amount` BIGINT NOT NULL DEFAULT 0,
    `status` TINYINT NOT NULL DEFAULT 0,
    `version` BIGINT NOT NULL DEFAULT 0,
    `expires_time` DATETIME(3) NOT NULL,
    `completed_time` DATETIME(3) NULL,
    `expired_time` DATETIME(3) NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`red_packet_id`),
    KEY `idx_red_packet_session` (`session_id`, `created_time`, `red_packet_id`),
    KEY `idx_red_packet_sender` (`sender_id`, `created_time`, `red_packet_id`),
    KEY `idx_red_packet_status_expiry` (`status`, `expires_time`, `red_packet_id`),
    CONSTRAINT `chk_red_packet_type` CHECK (`red_packet_type` IN (0, 1)),
    CONSTRAINT `chk_red_packet_status` CHECK (`status` IN (0, 1, 2)),
    CONSTRAINT `chk_red_packet_amounts` CHECK (`total_amount` > 0 AND `received_amount` >= 0 AND `refunded_amount` >= 0 AND `received_amount` + `refunded_amount` <= `total_amount`),
    CONSTRAINT `chk_red_packet_counts` CHECK (`total_count` > 0 AND `received_count` >= 0 AND `received_count` <= `total_count`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `red_packet_receive` (
    `red_packet_receive_id` BIGINT NOT NULL,
    `red_packet_id` BIGINT NOT NULL,
    `receiver_id` BIGINT NOT NULL,
    `amount` BIGINT NOT NULL,
    `received_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`red_packet_receive_id`),
    UNIQUE KEY `uk_red_packet_receive_packet_receiver` (`red_packet_id`, `receiver_id`),
    KEY `idx_red_packet_receive_packet_time` (`red_packet_id`, `received_at`, `receiver_id`),
    KEY `idx_red_packet_receive_receiver_time` (`receiver_id`, `received_at`, `red_packet_id`),
    CONSTRAINT `chk_red_packet_receive_amount` CHECK (`amount` > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `outbox_event` (
    `event_id` BIGINT NOT NULL,
    `aggregate_type` VARCHAR(64) NOT NULL,
    `aggregate_id` VARCHAR(128) NOT NULL,
    `event_type` VARCHAR(128) NOT NULL,
    `event_version` INT NOT NULL,
    `payload` JSON NOT NULL,
    `status` TINYINT NOT NULL DEFAULT 0,
    `retry_count` INT NOT NULL DEFAULT 0,
    `next_retry_at` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `last_error` VARCHAR(512) NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    `updated_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    `published_time` DATETIME(3) NULL,
    PRIMARY KEY (`event_id`),
    KEY `idx_outbox_status_retry` (`status`, `next_retry_at`, `event_id`),
    KEY `idx_outbox_aggregate` (`aggregate_type`, `aggregate_id`, `event_id`),
    KEY `idx_outbox_event_created` (`event_type`, `created_time`, `event_id`),
    CONSTRAINT `chk_outbox_status` CHECK (`status` IN (0, 1, 2)),
    CONSTRAINT `chk_outbox_retry` CHECK (`retry_count` >= 0),
    CONSTRAINT `chk_outbox_version` CHECK (`event_version` > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS `dead_letter_event` (
    `id` BIGINT NOT NULL,
    `source` VARCHAR(64) NOT NULL,
    `topic` VARCHAR(128) NOT NULL,
    `consumer_group` VARCHAR(128) NOT NULL,
    `event_id` VARCHAR(128) NULL,
    `event_type` VARCHAR(128) NOT NULL,
    `event_version` INT NOT NULL,
    `payload_digest` CHAR(64) NOT NULL,
    `error_code` VARCHAR(64) NOT NULL,
    `error_message` VARCHAR(512) NOT NULL,
    `retry_count` INT NOT NULL DEFAULT 0,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`id`),
    KEY `idx_dead_letter_event` (`event_id`, `created_time`, `id`),
    KEY `idx_dead_letter_source_created` (`source`, `created_time`, `id`),
    KEY `idx_dead_letter_type_created` (`event_type`, `created_time`, `id`),
    CONSTRAINT `chk_dead_letter_digest` CHECK (CHAR_LENGTH(`payload_digest`) = 64),
    CONSTRAINT `chk_dead_letter_retry` CHECK (`retry_count` >= 0),
    CONSTRAINT `chk_dead_letter_version` CHECK (`event_version` > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
