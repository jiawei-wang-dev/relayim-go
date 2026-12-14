-- Removing private metadata would lose recalls and access controls.
-- Restore a reviewed snapshot of the entire pre-chat system instead.
SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='Restore a reviewed pre-chat backup to downgrade';
