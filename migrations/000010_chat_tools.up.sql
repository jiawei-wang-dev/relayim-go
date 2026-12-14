-- Keep the accepted event immutable. Projections never overwrite the event
-- used for duplicate detection or advance a read / offline position.
CREATE TABLE IF NOT EXISTS chat_attachment (
    file_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    sender_id BIGINT NOT NULL,
    session_id BIGINT NOT NULL,
    client_message_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    file_name VARCHAR(255) NOT NULL,
    byte_size INT UNSIGNED NOT NULL,
    media_type VARCHAR(64) NOT NULL,
    digest CHAR(64) CHARACTER SET ascii NOT NULL,
    created_time DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (file_id),
    UNIQUE KEY uk_attachment_sender_client (sender_id,client_message_id),
    KEY idx_attachment_created (created_time),
    CHECK (byte_size BETWEEN 1 AND 10485760)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS chat_state (
    session_id BIGINT NOT NULL,
    change_seq BIGINT NOT NULL DEFAULT 0,
    announcement VARCHAR(600) NOT NULL DEFAULT '',
    author_id BIGINT NOT NULL DEFAULT 0,
    board_revision INT UNSIGNED NOT NULL DEFAULT 0,
    board_time DATETIME(3) NULL,
    PRIMARY KEY (session_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS chat_revision (
    message_id BIGINT NOT NULL,
    session_id BIGINT NOT NULL,
    change_seq BIGINT NOT NULL,
    revision INT UNSIGNED NOT NULL,
    recalled TINYINT NOT NULL,
    message_type TINYINT NOT NULL,
    content TEXT NOT NULL,
    updated_time DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (message_id),
    UNIQUE KEY uk_chat_changes (session_id,change_seq)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS chat_favorite (
    id BIGINT NOT NULL AUTO_INCREMENT,
    user_id BIGINT NOT NULL,
    message_id BIGINT NOT NULL,
    created_time DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uk_favorite_owner (user_id,message_id),
    KEY idx_favorite_page (user_id,id),
    KEY idx_favorite_target (message_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS chat_mention (
    id BIGINT NOT NULL AUTO_INCREMENT,
    user_id BIGINT NOT NULL,
    message_id BIGINT NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uk_mention_target (message_id,user_id),
    KEY idx_mention_page (user_id,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
