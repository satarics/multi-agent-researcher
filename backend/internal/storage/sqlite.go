package storage

import (
	"log"
	"multi-agent-researcher/backend/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func InitDB() *gorm.DB {
	db, err := gorm.Open(sqlite.Open("researcher.db"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Info),
	})
	if err != nil {
		log.Fatalf("Не удалось подключиться к базе данных: %v", err)
	}

	log.Println("Запуск автоматической миграции таблиц...")
	err = db.AutoMigrate(&models.Session{}, &models.AgentLog{}, &models.Report{})
	if err != nil {
		log.Fatalf("Ошибка миграции БД: %v", err)
	}

	log.Println("База данных успешно инициализирована и мигрирована")
	return db
}
