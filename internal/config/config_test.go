package config

import (
	"path/filepath"
	"testing"
)

func TestSaveAndLoadAppConfig(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "connections.json")
	source := AppConfig{
		ActiveProfile: "Local SQL",
		Profiles: []ConnectionProfile{
			{
				Name: "Local SQL",
				DBConfig: DBConfig{
					Server:            "localhost",
					Port:              1433,
					Database:          "master",
					User:              "sa",
					Password:          "secret",
					ConnectionTimeout: 30,
					Encrypt:           "disable",
				},
			},
		},
	}

	if err := SaveAppConfigToPath(path, source); err != nil {
		t.Fatalf("SaveAppConfigToPath() error = %v", err)
	}

	loaded, err := LoadAppConfigFromPath(path)
	if err != nil {
		t.Fatalf("LoadAppConfigFromPath() error = %v", err)
	}

	if loaded.ActiveProfile != source.ActiveProfile {
		t.Fatalf("ActiveProfile = %q, want %q", loaded.ActiveProfile, source.ActiveProfile)
	}

	if len(loaded.Profiles) != 1 {
		t.Fatalf("len(Profiles) = %d, want 1", len(loaded.Profiles))
	}

	if loaded.Profiles[0].ConnectionString() != source.Profiles[0].ConnectionString() {
		t.Fatalf("ConnectionString() = %q, want %q", loaded.Profiles[0].ConnectionString(), source.Profiles[0].ConnectionString())
	}
}
