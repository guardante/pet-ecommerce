package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Migrate применяет SQL-файлы из каталога dir в порядке сортировки имён.
//
// Повторный запуск безопасен (идемпотентность): каждая применённая миграция
// отмечается в таблице schema_migrations и второй раз не выполняется.
// Каждая миграция выполняется в транзакции — либо целиком, либо никак:
// наполовину применённая схема хуже, чем не применённая вовсе.
func Migrate(ctx context.Context, dsn string, dir string) error {
	// Простои протокол здесь обязателен: файлы миграций содержат сразу несколько
	// SQL-statement. Расширенный протокол pgx (используется по умолчанию) умеет
	// выполнять за один Exec только один statement и упадёт с ошибкой на
	// мультистейтменте; simple protocol отправляет SQL как есть.
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer conn.Close(ctx)

	// Таблица учёта применённых миграций: имя файла — первичный ключ,
	// поэтому одну и ту же миграцию физически нельзя записать дважды.
	const schemaSQL = `CREATE TABLE IF NOT EXISTS schema_migrations (
	name       TEXT PRIMARY KEY,
	applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`
	if _, err := conn.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read migrations dir %q: %w", dir, err)
	}

	// Собираем только *.sql и сортируем: os.ReadDir возвращает имена
	// в отсортированном виде, но порядок применения важен, поэтому фиксируем
	// сортировку явно и не полагаемся на поведение ReadDir.
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		files = append(files, e.Name())
	}
	sort.Strings(files)

	for _, name := range files {
		// EXISTS возвращает ровно одну строку с bool — проще, чем
		// SELECT и разбор pgx.ErrNoRows.
		var applied bool
		err := conn.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name,
		).Scan(&applied)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		sqlBytes, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return fmt.Errorf("read migration file %s: %w", name, err)
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin tx for migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		// Отметку о применении пишем в той же транзакции, что и саму миграцию:
		// тогда «схема обновлена, но не отмечена» невозможно даже при сбое.
		if _, err := tx.Exec(ctx,
			`INSERT INTO schema_migrations (name) VALUES ($1)`, name,
		); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
		fmt.Printf("migration applied: %s\n", name)
	}
	return nil
}
