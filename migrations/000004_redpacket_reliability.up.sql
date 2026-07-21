ALTER TABLE red_packet
    ADD COLUMN client_request_id VARCHAR(64) NULL AFTER sender_id,
    ADD COLUMN message_id BIGINT NULL AFTER client_request_id,
    ADD UNIQUE KEY uk_red_packet_sender_request (sender_id, client_request_id),
    ADD UNIQUE KEY uk_red_packet_message (message_id);

ALTER TABLE outbox_event
    ADD COLUMN locked_by VARCHAR(128) NULL AFTER status,
    ADD COLUMN locked_until DATETIME(3) NULL AFTER locked_by,
    ADD KEY idx_outbox_claim (status, locked_until, next_retry_at, event_id);

ALTER TABLE balance_log
    ADD UNIQUE KEY uk_balance_log_business_effect (user_id, type, related_id);
