CREATE TABLE IF NOT EXISTS `red_packet_outbox_replay_audit` (
    `replay_id` BIGINT NOT NULL,
    `event_id` BIGINT NOT NULL,
    `requested_by` VARCHAR(64) NOT NULL,
    `previous_retry_count` BIGINT NOT NULL,
    `previous_error` VARCHAR(64) NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`replay_id`),
    KEY `idx_red_packet_outbox_replay_event` (`event_id`, `created_time`, `replay_id`),
    CONSTRAINT `chk_red_packet_outbox_replay_retry` CHECK (`previous_retry_count` > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
