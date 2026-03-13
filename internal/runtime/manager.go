package runtime

import (
	"context"
	"database/sql"
	"sync"

	"go-sql-server-gui/internal/config"
	"go-sql-server-gui/internal/db"
)

type ConnectionManager struct {
	mu      sync.Mutex
	handles map[string]*connectionHandle
}

type connectionHandle struct {
	db  *sql.DB
	dsn string
}

func NewConnectionManager() *ConnectionManager {
	return &ConnectionManager{
		handles: make(map[string]*connectionHandle),
	}
}

func (m *ConnectionManager) Connect(ctx context.Context, profile config.ConnectionProfile) (*sql.DB, error) {
	dsn := profile.ConnectionString()

	m.mu.Lock()
	existing, ok := m.handles[profile.Name]
	if ok && existing.dsn == dsn {
		dbHandle := existing.db
		m.mu.Unlock()
		if err := dbHandle.PingContext(ctx); err == nil {
			return dbHandle, nil
		}

		_ = dbHandle.Close()
		m.mu.Lock()
		delete(m.handles, profile.Name)
		m.mu.Unlock()
	} else {
		m.mu.Unlock()
	}

	dbHandle, err := db.Connect(ctx, profile.AsDBConfig())
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	if existing, ok := m.handles[profile.Name]; ok {
		_ = existing.db.Close()
	}
	m.handles[profile.Name] = &connectionHandle{db: dbHandle, dsn: dsn}
	m.mu.Unlock()

	return dbHandle, nil
}

func (m *ConnectionManager) Get(name string) (*sql.DB, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	handle, ok := m.handles[name]
	if !ok {
		return nil, false
	}
	return handle.db, true
}

func (m *ConnectionManager) IsConnected(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.handles[name]
	return ok
}

func (m *ConnectionManager) Disconnect(name string) {
	m.mu.Lock()
	handle, ok := m.handles[name]
	if ok {
		delete(m.handles, name)
	}
	m.mu.Unlock()

	if ok {
		_ = handle.db.Close()
	}
}

func (m *ConnectionManager) CloseAll() {
	m.mu.Lock()
	handles := m.handles
	m.handles = make(map[string]*connectionHandle)
	m.mu.Unlock()

	for _, handle := range handles {
		_ = handle.db.Close()
	}
}
