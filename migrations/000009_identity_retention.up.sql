ALTER TABLE message_publish_identity
    ADD COLUMN created_time DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    ADD KEY idx_publish_identity_created (created_time);
