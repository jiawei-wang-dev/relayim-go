-- Apply with chat writers paused. These tables are introduced in 000010.
-- Previously uploaded rows were created only after a successful object write.
-- Never rewrite the immutable events or change any read/offline position.
ALTER TABLE chat_attachment
    ADD COLUMN ready_at DATETIME(3) NULL,
    ADD COLUMN message_id BIGINT NULL,
    ADD UNIQUE KEY uk_attachment_published (message_id),
    ADD CONSTRAINT fk_attachment_message FOREIGN KEY (message_id) REFERENCES message (message_id),
    ADD CONSTRAINT fk_attachment_member FOREIGN KEY (sender_id,session_id) REFERENCES user_session (user_id,session_id);

UPDATE chat_attachment a
    LEFT JOIN message m ON m.sender_id=a.sender_id AND m.client_message_id=a.client_message_id
        AND m.session_id=a.session_id AND m.type=4
        AND JSON_UNQUOTE(JSON_EXTRACT(IF(JSON_VALID(m.content),m.content,'{}'),'$.file.id'))=a.file_id
SET a.ready_at=a.created_time, a.message_id=m.message_id
WHERE a.ready_at IS NULL;

ALTER TABLE chat_state
    ADD CONSTRAINT fk_chat_session FOREIGN KEY (session_id) REFERENCES session (session_id);
ALTER TABLE chat_revision
    ADD CONSTRAINT fk_revision_message FOREIGN KEY (message_id) REFERENCES message (message_id),
    ADD CONSTRAINT fk_revision_session FOREIGN KEY (session_id) REFERENCES session (session_id);

-- Keep a single active link per pair. A subsequent re-save gets a fresh
-- monotonically increasing pagination key. Archived links never appear in lists.
ALTER TABLE chat_favorite
    ADD COLUMN deleted_at DATETIME(3) NULL,
    ADD COLUMN active_link TINYINT GENERATED ALWAYS AS (IF(deleted_at IS NULL,1,NULL)) STORED,
    DROP INDEX uk_favorite_owner, DROP INDEX idx_favorite_page,
    ADD UNIQUE KEY uk_favorite_active (user_id,message_id,active_link),
    ADD KEY idx_favorite_active_page (user_id,active_link,id),
    ADD CONSTRAINT fk_favorite_user FOREIGN KEY (user_id) REFERENCES user (user_id),
    ADD CONSTRAINT fk_favorite_message FOREIGN KEY (message_id) REFERENCES message (message_id);

ALTER TABLE chat_mention
    ADD COLUMN deleted_at DATETIME(3) NULL,
    ADD COLUMN active_link TINYINT GENERATED ALWAYS AS (IF(deleted_at IS NULL,1,NULL)) STORED,
    DROP INDEX uk_mention_target, DROP INDEX idx_mention_page,
    ADD UNIQUE KEY uk_mention_active (message_id,user_id,active_link),
    ADD KEY idx_mention_active_page (user_id,active_link,id),
    ADD CONSTRAINT fk_mention_user FOREIGN KEY (user_id) REFERENCES user (user_id),
    ADD CONSTRAINT fk_mention_message FOREIGN KEY (message_id) REFERENCES message (message_id);
