// Package migrate applies ordered, checksummed schema changes under a MySQL lock.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type chatForeignKey struct {
	name    string
	columns string
}

// Each ALTER in 000011 is atomic on InnoDB. The first new foreign key is
// the commit witness. Verify the remaining columns and indexes before
// accepting a missing checkpoint. Unexpected shapes need operator review.
func chatStepExists(ctx context.Context, conn *sql.Conn, step int) (bool, error) {
	var table string
	var keys []chatForeignKey
	switch step {
	case 1:
		table = "chat_attachment"
		keys = []chatForeignKey{
			{name: "fk_attachment_message", columns: "message_id:message.message_id"},
			{name: "fk_attachment_member", columns: "sender_id:user_session.user_id,session_id:user_session.session_id"},
		}
	case 3:
		table = "chat_state"
		keys = []chatForeignKey{
			{name: "fk_chat_session", columns: "session_id:session.session_id"},
		}
	case 4:
		table = "chat_revision"
		keys = []chatForeignKey{
			{name: "fk_revision_message", columns: "message_id:message.message_id"},
			{name: "fk_revision_session", columns: "session_id:session.session_id"},
		}
	case 5, 6:
		name := "favorite"
		if step == 6 {
			name = "mention"
		}
		table = "chat_" + name
		keys = []chatForeignKey{
			{name: "fk_" + name + "_user", columns: "user_id:user.user_id"},
			{name: "fk_" + name + "_message", columns: "message_id:message.message_id"},
		}
	default:
		return false, errors.New("unknown chat migration DDL step")
	}
	for i, key := range keys {
		var actual sql.NullString
		err := conn.QueryRowContext(ctx, `SELECT GROUP_CONCAT(CONCAT(COLUMN_NAME,':',REFERENCED_TABLE_NAME,'.',REFERENCED_COLUMN_NAME) ORDER BY ORDINAL_POSITION)
 FROM information_schema.key_column_usage WHERE table_schema=DATABASE() AND table_name=? AND constraint_name=? AND referenced_table_schema=DATABASE()`, table, key.name).Scan(&actual)
		if err != nil {
			return false, err
		}
		if i == 0 && !actual.Valid {
			return false, nil
		}
		if actual.String != key.columns {
			return false, fmt.Errorf("unexpected foreign key %s.%s", table, key.name)
		}
	}
	switch step {
	case 1:
		if err := verifyChatColumns(ctx, conn, table, []columnSpec{
			{name: "ready_at", sqlType: "datetime(3)", nullable: "YES"},
			{name: "message_id", sqlType: "bigint", nullable: "YES"},
		}); err != nil {
			return false, err
		}
		if err := verifyIndex(ctx, conn, table, "uk_attachment_published", "message_id", 0); err != nil {
			return false, err
		}
	case 5, 6:
		if err := verifyChatColumns(ctx, conn, table, []columnSpec{
			{name: "deleted_at", sqlType: "datetime(3)", nullable: "YES"},
			{name: "active_link", sqlType: "tinyint", nullable: "YES", extra: "STORED GENERATED"},
		}); err != nil {
			return false, err
		}
		name := strings.TrimPrefix(table, "chat_")
		expected := "user_id,message_id,active_link"
		if step == 6 {
			expected = "message_id,user_id,active_link"
		}
		if err := verifyIndex(ctx, conn, table, "uk_"+name+"_active", expected, 0); err != nil {
			return false, err
		}
		if err := verifyIndex(ctx, conn, table, "idx_"+name+"_active_page", "user_id,active_link,id", 1); err != nil {
			return false, err
		}
	}
	return true, nil
}

func verifyChatColumns(ctx context.Context, conn *sql.Conn, table string, specs []columnSpec) error {
	for _, spec := range specs {
		var actual columnSpec
		var expression string
		err := conn.QueryRowContext(ctx, `SELECT COLUMN_TYPE,IS_NULLABLE,EXTRA,GENERATION_EXPRESSION
 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name=? AND column_name=?`, table, spec.name).
			Scan(&actual.sqlType, &actual.nullable, &actual.extra, &expression)
		if err != nil {
			return err
		}
		actual.name = spec.name
		if actual != spec {
			return fmt.Errorf("unexpected schema for %s.%s", table, spec.name)
		}
		if spec.name == "active_link" {
			normalized := strings.NewReplacer("`", "", " ", "", "(", "", ")", "").Replace(strings.ToLower(expression))
			if normalized != "ifdeleted_atisnull,1,null" {
				return fmt.Errorf("unexpected generated expression for %s.active_link", table)
			}
		}
	}
	return nil
}
