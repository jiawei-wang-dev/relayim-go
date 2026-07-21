CREATE TABLE IF NOT EXISTS `single_session_pair` (
    `user_low_id` BIGINT NOT NULL,
    `user_high_id` BIGINT NOT NULL,
    `session_id` BIGINT NOT NULL,
    `created_time` DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (`user_low_id`, `user_high_id`),
    UNIQUE KEY `uk_single_session_pair_session` (`session_id`),
    CONSTRAINT `chk_single_session_pair_order` CHECK (`user_low_id` < `user_high_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
