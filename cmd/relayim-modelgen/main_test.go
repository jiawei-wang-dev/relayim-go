package main

import (
	"strings"
	"testing"
)

func TestParseTablesUsesMigrationColumns(t *testing.T) {
	tables, err := parseTables("CREATE TABLE IF NOT EXISTS `message` (\n`message_id` BIGINT NOT NULL,\n`client_message_id` VARCHAR(64) NULL\n) ENGINE=InnoDB;")
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) != 1 || len(tables[0].Fields) != 2 {
		t.Fatalf("unexpected parsed schema: %#v", tables)
	}
	if tables[0].Fields[1].GoType != "sql.NullString" {
		t.Fatalf("nullable string mapping mismatch: %s", tables[0].Fields[1].GoType)
	}
	generated, err := render(tables)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(generated), "ClientMessageId sql.NullString") {
		t.Fatalf("generated model omitted nullable client id:\n%s", generated)
	}
}
