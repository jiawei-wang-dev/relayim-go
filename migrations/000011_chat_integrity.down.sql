-- This migration preserves archived links and file ownership. Downgrading to
-- the previous uniqueness model cannot represent re-saved links. Restore a
-- verified snapshot taken with writers paused, or fix forward.
SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='Restore a reviewed backup of the chat tables to downgrade';
