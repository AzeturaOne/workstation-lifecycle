package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

var DB *sql.DB

// Инициализация подключения к базе данных и создание начального администратора
func InitDB() error {
	host := getEnv("DB_HOST", "localhost")
	port := getEnv("DB_PORT", "5432")
	user := getEnv("DB_USER", "postgres")
	password := getEnv("DB_PASSWORD", "postgres")
	databaseName := getEnv("DB_NAME", "workstation_lifecycle")
	sslMode := getEnv("DB_SSLMODE", "disable")

	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		host, port, user, password, databaseName, sslMode,
	)

	var err error
	DB, err = sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("ошибка открытия соединения с БД: %w", err)
	}

	DB.SetMaxOpenConns(25)
	DB.SetMaxIdleConns(5)
	DB.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := DB.PingContext(ctx); err != nil {
		return fmt.Errorf("не удалось подключиться к PostgreSQL: %w", err)
	}

	if err := ensureInitialAdmin(ctx); err != nil {
		return err
	}

	log.Println("Подключение к базе данных установлено")
	return nil
}

func ensureInitialAdmin(ctx context.Context) error {
	var count int
	if err := DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return fmt.Errorf("ошибка проверки таблицы users: %w", err)
	}
	if count > 0 {
		return nil
	}

	adminUser := strings.TrimSpace(os.Getenv("INITIAL_ADMIN_USER"))
	adminPass := os.Getenv("INITIAL_ADMIN_PASSWORD")
	if adminUser == "" || strings.TrimSpace(adminPass) == "" {
		return errors.New("таблица users пуста: необходимо задать переменные окружения INITIAL_ADMIN_USER и INITIAL_ADMIN_PASSWORD")
	}

	sum := sha256.Sum256([]byte(adminPass))
	passwordHash := hex.EncodeToString(sum[:])

	const insertAdminSQL = `
		INSERT INTO users (username, password_hash, role)
		VALUES ($1, $2, 'admin')
		ON CONFLICT (username) DO NOTHING
	`
	if _, err := DB.ExecContext(ctx, insertAdminSQL, adminUser, passwordHash); err != nil {
		return fmt.Errorf("ошибка создания начального администратора: %w", err)
	}

	log.Printf("Создан начальный администратор '%s'", adminUser)
	return nil
}

func CloseDB() {
	if DB != nil {
		_ = DB.Close()
	}
}

func getEnv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
