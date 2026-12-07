package accountkit

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/secretbox"

	_ "modernc.org/sqlite"
)

func TestExportAllFollowsForeignKeysAndOpensSealedValues(t *testing.T) {
	db, err := sql.Open("sqlite", "file:exp?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	kr, err := secretbox.FromKey(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := kr.Seal("totp", "JBSWY3DP")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT, totp_secret TEXT, password_hash TEXT)`,
		`CREATE TABLE orders (id INTEGER PRIMARY KEY, user_id INTEGER, total INTEGER)`,
		`CREATE TABLE order_items (id INTEGER PRIMARY KEY, order_id INTEGER REFERENCES orders(id), sku TEXT)`,
		`CREATE TABLE payments (id INTEGER PRIMARY KEY, order_id INTEGER REFERENCES orders(id), card_token TEXT, blobby BLOB)`,
		`CREATE TABLE certificates (id INTEGER PRIMARY KEY, email TEXT, serial TEXT)`,
		`INSERT INTO certificates VALUES (1, 'A@X', 's1'), (2, 'b@x', 's2')`,
		`CREATE TABLE unrelated (id INTEGER PRIMARY KEY, note TEXT)`,
		`INSERT INTO users VALUES (1, 'a@x', '` + sealed + `', 'hash'), (2, 'b@x', '', 'h2')`,
		`INSERT INTO orders VALUES (10, 1, 500), (11, 2, 900)`,
		`INSERT INTO order_items VALUES (100, 10, 'sku-a'), (101, 11, 'sku-b')`,
		`INSERT INTO payments VALUES (1000, 10, 'tok', x'ff00'), (1001, 11, 'other', NULL)`,
		`INSERT INTO unrelated VALUES (1, 'nope')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	out, err := ExportAll(context.Background(), ExportOptions{
		DB: db, Dialect: "sqlite", UserID: 1, Sensitive: true, Purposes: []string{"totp"},
		Open: func(p, s string) (string, error) { return kr.Open(p, s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	tables := out["tables"].(map[string]any)
	if _, ok := tables["unrelated"]; ok {
		t.Fatalf("unrelated table exported")
	}
	users := tables["users"].([]map[string]any)
	if len(users) != 1 || users[0]["totp_secret"] != "JBSWY3DP" || users[0]["password_hash"] != "hash" {
		t.Fatalf("users not exported decrypted: %v", users)
	}
	if n := len(tables["orders"].([]map[string]any)); n != 1 {
		t.Fatalf("orders = %d", n)
	}
	items := tables["order_items"].([]map[string]any)
	if len(items) != 1 || items[0]["sku"] != "sku-a" {
		t.Fatalf("child table through FK wrong: %v", items)
	}
	pay := tables["payments"].([]map[string]any)
	if len(pay) != 1 || !strings.HasPrefix(pay[0]["blobby"].(string), "base64:") {
		t.Fatalf("payments wrong: %v", pay)
	}
	if c := tables["certificates"].([]map[string]any); len(c) != 1 || c[0]["serial"] != "s1" {
		t.Fatalf("email-keyed table wrong: %v", c)
	}
	if w := out["warnings"].([]string); len(w) != 0 {
		t.Fatalf("unexpected warnings %v", w)
	}
}

func TestExportAllWithholdsSealedAndBusinessIsOptIn(t *testing.T) {
	db, err := sql.Open("sqlite", "file:exp2?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	kr, err := secretbox.FromKey(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := kr.Seal("totp", "JBSWY3DP")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT, totp_secret TEXT)`,
		`CREATE TABLE business_config (id INTEGER PRIMARY KEY, note TEXT)`,
		`CREATE TABLE login_sessions (id INTEGER PRIMARY KEY, note TEXT)`,
		`INSERT INTO users VALUES (1, 'a@x', '` + sealed + `')`,
		`INSERT INTO business_config VALUES (1, 'cfg')`,
		`INSERT INTO login_sessions VALUES (1, 'sess')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	base := ExportOptions{DB: db, Dialect: "sqlite", UserID: 1, Purposes: []string{"totp"}, Open: func(p, s string) (string, error) { return kr.Open(p, s) }}
	out, err := ExportAll(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	tables := out["tables"].(map[string]any)
	if u := tables["users"].([]map[string]any); u[0]["totp_secret"] != "withheld" {
		t.Fatalf("sealed value leaked without Sensitive: %v", u)
	}
	if _, ok := tables["business_config"]; ok {
		t.Fatal("business table exported without Business")
	}
	if w := out["warnings"].([]string); len(w) != 0 {
		t.Fatalf("a non-admin export must not carry a notice: %v", w)
	}
	adm := base
	adm.AdminNotice = true
	aout, err := ExportAll(context.Background(), adm)
	if err != nil {
		t.Fatal(err)
	}
	if w := aout["warnings"].([]string); len(w) != 1 || w[0] != AdminNoticeText {
		t.Fatalf("admin notice missing: %v", w)
	}
	base.Sensitive, base.Business = true, true
	out, err = ExportAll(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	tables = out["tables"].(map[string]any)
	if _, ok := tables["business_config"]; !ok {
		t.Fatal("Business did not add business_config")
	}
	if _, ok := tables["login_sessions"]; ok {
		t.Fatal("session table must never be exported")
	}
	if u := tables["users"].([]map[string]any); u[0]["totp_secret"] != "JBSWY3DP" {
		t.Fatalf("admin did not get decrypted value: %v", u)
	}
}
