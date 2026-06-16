package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Session представляет одну исследовательскую сессию пользователя
type Session struct {
	ID        string         `gorm:"primaryKey;type:varchar(36)" json:"id"`
	UserQuery string         `gorm:"type:text;not null" json:"user_query"`
	Status    string         `gorm:"type:varchar(20);default:'pending'" json:"status"` // pending, processing, completed, failed
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	// Связи
	Logs   []AgentLog `gorm:"foreignKey:SessionID" json:"logs,omitempty"`
	Report *Report    `gorm:"foreignKey:SessionID" json:"report,omitempty"`
}

// BeforeCreate автоматически генерирует UUID перед сохранением в SQLite
func (s *Session) BeforeCreate(tx *gorm.DB) (err error) {
	s.ID = uuid.New().String()
	return
}

// AgentLog хранит трассировку шагов мультиагентной системы (Smart Documentation)
type AgentLog struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionID string    `gorm:"type:varchar(36);index" json:"session_id"`
	AgentName string    `gorm:"type:varchar(50)" json:"agent_name"` // Planner, Researcher, Critic, System
	StepType  string    `gorm:"type:varchar(20)" json:"step_type"`  // thought, tool_call, observation, error
	Content   string    `gorm:"type:text" json:"content"`           // Текст "мысли" или результат инструмента
	Timestamp time.Time `json:"timestamp"`
}

// Report хранит финальный агрегированный результат исследования
type Report struct {
	ID           uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionID    string    `gorm:"type:varchar(36);uniqueIndex" json:"session_id"`
	FinalText    string    `gorm:"type:text" json:"final_text"`
	QualityScore string    `gorm:"type:varchar(100)" json:"quality_score"` // JSON-строка от Критика (полнота, точность)
	CreatedAt    time.Time `json:"created_at"`
}
