package objstore

import "testing"

func TestConfigFromSettings(t *testing.T) {
	vals := map[string]string{
		SettingAccountID: " acc ", SettingBucket: "b", SettingAccessKeyID: "k", SettingSecretAccessKey: "s",
		SettingPrefix: "/cshop/", SettingPublicBase: "https://cdn.cshop.top/",
	}
	cfg := ConfigFromSettings(func(k string) string { return vals[k] })
	if !cfg.Configured() || cfg.Endpoint != "acc.r2.cloudflarestorage.com" || cfg.Prefix != "cshop" || cfg.PublicBase != "https://cdn.cshop.top" || cfg.Region != "auto" {
		t.Fatalf("unexpected config %+v", cfg)
	}
}

func TestHolderRebuildsOnChange(t *testing.T) {
	bucket := "one"
	h := NewHolder(func() Config {
		return Config{Endpoint: "e.example.com", Bucket: bucket, AccessKeyID: "k", SecretAccessKey: "s"}.Normalize()
	})
	a, err := h.Store()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := h.Store(); a != b {
		t.Fatal("store must be cached")
	}
	bucket = "two"
	if c, _ := h.Store(); c == a || c.Bucket() != "two" {
		t.Fatal("store must rebuild when the config changes")
	}
	empty := NewHolder(func() Config { return Config{} })
	if _, err := empty.Store(); err == nil || empty.Configured() {
		t.Fatal("unconfigured holder must error")
	}
}
