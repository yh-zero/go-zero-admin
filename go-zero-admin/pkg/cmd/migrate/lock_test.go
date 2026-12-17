package main

import (
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// 两个独立迁移器共用同一把锁和版本行，实际的加锁、选脚本、写 dirty 顺序由 golang-migrate 执行。
type migrationFixture struct {
	database.Driver
	mu      sync.Mutex
	version int
	dirty   bool
	readErr error
	writes  int
	scripts []string
}

func (db *migrationFixture) Lock() error {
	db.mu.Lock()
	return nil
}

func (db *migrationFixture) Unlock() error {
	db.mu.Unlock()
	return nil
}

func (db *migrationFixture) Close() error { return nil }

func (db *migrationFixture) Version() (int, bool, error) {
	return db.version, db.dirty, db.readErr
}

func (db *migrationFixture) SetVersion(version int, dirty bool) error {
	db.writes++
	db.version, db.dirty = version, dirty
	return nil
}

func (db *migrationFixture) Run(r io.Reader) error {
	body, err := io.ReadAll(r)
	db.scripts = append(db.scripts, string(body))
	return err
}

func (db *migrationFixture) migrator(t *testing.T, plan migrationPlan) *migrate.Migrate {
	t.Helper()
	src, err := iofs.New(fstest.MapFS{
		"2_baseline.down.sql": {Data: []byte("down-2")},
		"3_change.down.sql":   {Data: []byte("down-3")},
		"3_change.up.sql":     {Data: []byte("up-3")},
		"4_change.down.sql":   {Data: []byte("down-4")},
		"4_change.up.sql":     {Data: []byte("up-4")},
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "fixture", checkedDriver{Driver: db, plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if srcErr, dbErr := m.Close(); srcErr != nil || dbErr != nil {
			t.Error(srcErr, dbErr)
		}
	})
	return m
}

func TestConcurrentDownUsesPreflightVersion(t *testing.T) {
	for start, want := range map[int]string{4: "down-4", 3: "down-3"} {
		db := &migrationFixture{version: start}
		plan := migrationPlan{start: uint(start), target: uint(start - 1)}
		first, second := db.migrator(t, plan), db.migrator(t, plan)
		results := make(chan error, 2)
		// 两个命令都已按相同版本完成预检，随后才允许竞争锁。
		db.mu.Lock()
		go func() { results <- first.Steps(-1) }()
		go func() { results <- second.Steps(-1) }()
		db.mu.Unlock()
		var successes int
		for range 2 {
			if err := <-results; err == nil {
				successes++
			} else if !errors.Is(err, errMigrationStateChanged) {
				t.Fatal(err)
			}
		}
		if successes != 1 || db.version != start-1 || db.dirty || db.writes != 2 || !slices.Equal(db.scripts, []string{want}) {
			t.Fatalf("起点 %d 成功次数 %d，版本 %d dirty=%t，写入 %d 次，脚本 %v", start, successes, db.version, db.dirty, db.writes, db.scripts)
		}
		if !db.mu.TryLock() {
			t.Fatal("预检起点不符时必须释放锁")
		}
		db.mu.Unlock()
	}
}

func TestMigrationRechecksStateUnderLock(t *testing.T) {
	force := func(m *migrate.Migrate) error { return m.Force(2) }
	down := func(m *migrate.Migrate) error { return m.Steps(-1) }
	for _, tc := range []struct {
		name    string
		plan    migrationPlan
		version int
		dirty   bool
		readErr error
		run     func(*migrate.Migrate) error
	}{
		{"升级前版本已回退", migrationPlan{start: 3, target: 4}, 2, false, nil, (*migrate.Migrate).Up},
		{"回退前起点已低于目标", migrationPlan{start: 4, target: 3}, 2, false, nil, down},
		{"回退前版本记录丢失", migrationPlan{start: 3, target: 2}, database.NilVersion, false, nil, down},
		{"回退前进入 dirty", migrationPlan{start: 3, target: 2}, 3, true, nil, down},
		{"修复前版本已升级", migrationPlan{start: 3, dirty: true, target: 2}, 4, true, nil, force},
		{"修复前已清除 dirty", migrationPlan{start: 3, dirty: true, target: 2}, 3, false, nil, force},
		{"修复前出现新 dirty", migrationPlan{start: 3, target: 2}, 3, true, nil, force},
		{"锁内查询失败", migrationPlan{start: 3, target: 2}, 3, false, errors.New("模拟读取失败"), force},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &migrationFixture{version: tc.version, dirty: tc.dirty, readErr: tc.readErr}
			m := db.migrator(t, tc.plan)
			err := tc.run(m)
			want := errMigrationStateChanged
			if tc.readErr != nil {
				want = tc.readErr
			}
			if !errors.Is(err, want) || db.writes != 0 || len(db.scripts) != 0 {
				t.Fatalf("起点复核失败后不应执行任何写入，错误 %v，写入 %d 次，脚本 %v", err, db.writes, db.scripts)
			}
			if !db.mu.TryLock() {
				t.Fatal("复核失败后锁未释放")
			}
			db.mu.Unlock()
		})
	}
}

func TestForceRepairsUnchangedDirtyVersion(t *testing.T) {
	db := &migrationFixture{version: 3, dirty: true}
	m := db.migrator(t, migrationPlan{start: 3, dirty: true, target: 2})
	if err := m.Force(2); err != nil || db.version != 2 || db.dirty || db.writes != 1 || len(db.scripts) != 0 {
		t.Fatalf("合法修复失败，错误 %v，版本 %d dirty=%t，写入 %d 次", err, db.version, db.dirty, db.writes)
	}
}

func TestRequireMigrationLock(t *testing.T) {
	const base = "reader@tcp(localhost:3306)/fixture"
	for _, query := range []string{"?x-no-lock=true", "?x-no-lock=1", "?x-no-lock=false&x-no-lock=True", "?x-no-lock=bad"} {
		if err := requireMigrationLock(base + query); err == nil {
			t.Fatalf("不应允许 %s", query)
		}
	}
	for _, query := range []string{"", "?x-no-lock=0", "?x-no-lock=false&loc=Asia%2FShanghai"} {
		if err := requireMigrationLock(base + query); err != nil {
			t.Fatal(err)
		}
	}
}
