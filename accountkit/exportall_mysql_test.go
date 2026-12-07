package accountkit

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/CarlSinclair/csuit-libs/secretbox"

	_ "github.com/go-sql-driver/mysql"
)

func TestExportAllMySQL(t *testing.T) {
	dsn := os.Getenv("ACCOUNTKIT_MYSQL_DSN")
	if dsn == "" {
		t.Skip("ACCOUNTKIT_MYSQL_DSN not set")
	}
	db, err := sql.Open("mysql", dsn)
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
	for _, tbl := range []string{"payments", "order_items", "orders", "certificates", "unrelated", "users"} {
		if _, err := db.Exec("DROP TABLE IF EXISTS " + tbl); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, tbl := range []string{"payments", "order_items", "orders", "certificates", "unrelated", "users"} {
			if _, err := db.Exec("DROP TABLE IF EXISTS " + tbl); err != nil {
				t.Logf("cleanup %s: %v", tbl, err)
			}
		}
	}()
	for _, stmt := range []string{
		`CREATE TABLE users (id INT PRIMARY KEY, email VARCHAR(100), totp_secret TEXT, password_hash VARCHAR(100))`,
		`CREATE TABLE orders (id INT PRIMARY KEY, user_id INT, total INT)`,
		`CREATE TABLE order_items (id INT PRIMARY KEY, order_id INT, sku VARCHAR(50), FOREIGN KEY (order_id) REFERENCES orders(id))`,
		`CREATE TABLE payments (id INT PRIMARY KEY, order_id INT, card_token VARCHAR(50), blobby BLOB, FOREIGN KEY (order_id) REFERENCES orders(id))`,
		`CREATE TABLE certificates (id INT PRIMARY KEY, email VARCHAR(100), serial VARCHAR(50))`,
		`INSERT INTO certificates VALUES (1, 'A@X', 's1'), (2, 'b@x', 's2')`,
		`CREATE TABLE unrelated (id INT PRIMARY KEY, note VARCHAR(50))`,
		`INSERT INTO users VALUES (1, 'a@x', '` + sealed + `', 'hash'), (2, 'b@x', '', 'h2')`,
		`INSERT INTO orders VALUES (10, 1, 500), (11, 2, 900)`,
		`INSERT INTO order_items VALUES (100, 10, 'sku-a'), (101, 11, 'sku-b')`,
		`INSERT INTO payments VALUES (1000, 10, 'tok', 0xff00), (1001, 11, 'other', NULL)`,
		`INSERT INTO unrelated VALUES (1, 'nope')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	out, err := ExportAll(context.Background(), ExportOptions{
		DB: db, Dialect: "mysql", UserID: 1, Sensitive: true, Purposes: []string{"totp"},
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
