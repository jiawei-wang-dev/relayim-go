ALTER TABLE balance_log DROP INDEX uk_balance_log_business_effect;
ALTER TABLE outbox_event DROP INDEX idx_outbox_claim, DROP COLUMN locked_until, DROP COLUMN locked_by;
ALTER TABLE red_packet DROP INDEX uk_red_packet_message, DROP INDEX uk_red_packet_sender_request, DROP COLUMN message_id, DROP COLUMN client_request_id;
