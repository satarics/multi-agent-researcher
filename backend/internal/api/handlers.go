package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"multi-agent-researcher/backend/internal/models"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type SessionHandler struct {
	DB *gorm.DB
}

func NewSessionHandler(db *gorm.DB) *SessionHandler {
	return &SessionHandler{DB: db}
}

type CreateSessionRequest struct {
	Query string `json:"query"`
}

func (h *SessionHandler) CreateSession(c *fiber.Ctx) error {
	req := new(CreateSessionRequest)
	if err := c.BodyParser(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Неверный формат запроса"})
	}
	if req.Query == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Запрос пользователя (query) не может быть пустым"})
	}

	session := models.Session{
		UserQuery: req.Query,
		Status:    "pending",
	}
	if err := h.DB.Create(&session).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Не удалось сохранить сессию в базу данных"})
	}

	systemLog := models.AgentLog{
		SessionID: session.ID,
		AgentName: "System",
		StepType:  "thought",
		Content:   "Сессия успешно инициализирована. Ожидание подключения агентов...",
		Timestamp: time.Now(),
	}
	h.DB.Create(&systemLog)

	sysLogJSON := fmt.Sprintf(`{"agent_name":"System","step_type":"thought","content":"%s"}`, systemLog.Content)
	NewBroker.Publish(session.ID, sysLogJSON)

	go func(sID, q string) {
		time.Sleep(500 * time.Millisecond)
		colabURL := os.Getenv("COLAB_URL")
		if colabURL == "" {
			colabURL = "http://localhost:8000"
			log.Println("Предупреждение: COLAB_URL не установлен, используется localhost:8000")
		}
		log.Printf("Вызов Colab API: %s", colabURL)

		payload := map[string]string{
			"session_id": sID,
			"query":      q,
		}
		payloadJSON, _ := json.Marshal(payload)
		resp, err := http.Post(colabURL+"/run-research", "application/json", bytes.NewBuffer(payloadJSON))
		if err != nil {
			log.Printf("Ошибка вызова Colab: %v", err)
			return
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		log.Printf("Ответ Colab: %s", string(body))

		var colabResp map[string]interface{}
		if err := json.Unmarshal(body, &colabResp); err != nil {
			log.Printf("Ошибка парсинга ответа Colab: %v", err)
			return
		}

		taskID, ok := colabResp["task_id"].(string)
		if !ok || taskID == "" {
			log.Printf("Colab не вернул task_id")
			return
		}

		go pollColabLogs(h, sID, colabURL, taskID)
	}(session.ID, session.UserQuery)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message":    "Исследование запущено",
		"session_id": session.ID,
	})
}

func (h *SessionHandler) GetSession(c *fiber.Ctx) error {
	id := c.Params("id")
	var session models.Session
	err := h.DB.Preload("Logs").Preload("Report").First(&session, "id = ?", id).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Сессия исследования не найдена"})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Ошибка при чтении из базы данных"})
	}
	return c.JSON(session)
}

type AddLogRequest struct {
	AgentName string `json:"agent_name"`
	StepType  string `json:"step_type"`
	Content   string `json:"content"`
}

func (h *SessionHandler) AddAgentLog(c *fiber.Ctx) error {
	id := c.Params("id")
	var session models.Session
	if err := h.DB.First(&session, "id = ?", id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Сессия не найдена"})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Ошибка БД"})
	}

	req := new(AddLogRequest)
	if err := c.BodyParser(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Неверный формат лога"})
	}

	agentLog := models.AgentLog{
		SessionID: id,
		AgentName: req.AgentName,
		StepType:  req.StepType,
		Content:   req.Content,
		Timestamp: time.Now(),
	}
	if err := h.DB.Create(&agentLog).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Не удалось сохранить лог"})
	}

	logJSON := fmt.Sprintf(`{"agent_name":"%s","step_type":"%s","content":"%s"}`,
		req.AgentName,
		req.StepType,
		strings.ReplaceAll(strings.ReplaceAll(req.Content, `"`, `\"`), "\n", `\n`),
	)
	NewBroker.Publish(id, logJSON)
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"message": "Лог успешно добавлен"})
}

type UpdateStatusRequest struct {
	Status       string `json:"status"`
	FinalReport  string `json:"final_report,omitempty"`
	QualityScore string `json:"quality_score,omitempty"`
}

func (h *SessionHandler) UpdateSessionStatus(c *fiber.Ctx) error {
	id := c.Params("id")
	var session models.Session
	if err := h.DB.First(&session, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Сессия не найдена"})
	}

	req := new(UpdateStatusRequest)
	if err := c.BodyParser(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Неверный формат"})
	}

	session.Status = req.Status
	h.DB.Save(&session)

	if req.Status == "completed" && req.FinalReport != "" {
		report := models.Report{
			SessionID:    id,
			FinalText:    req.FinalReport,
			QualityScore: req.QualityScore,
			CreatedAt:    time.Now(),
		}
		h.DB.Save(&report)
		NewBroker.Publish(id, "REPORT_READY: "+req.FinalReport)
	}
	return c.JSON(fiber.Map{"message": "Статус сессии обновлен"})
}

func (h *SessionHandler) StreamSessionLogs(c *fiber.Ctx) error {
	id := c.Params("id")
	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	c.Set("Connection", "keep-alive")
	c.Set("Transfer-Encoding", "chunked")
	ctx := c.Context()

	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		logChan := NewBroker.Subscribe(id)
		defer NewBroker.Unsubscribe(id, logChan)

		var existingLogs []models.AgentLog
		if err := h.DB.Where("session_id = ?", id).Order("timestamp ASC").Find(&existingLogs).Error; err == nil {
			for _, log := range existingLogs {
				logJSON := fmt.Sprintf(`{"agent_name":"%s","step_type":"%s","content":"%s","timestamp":"%s"}`,
					log.AgentName,
					log.StepType,
					strings.ReplaceAll(strings.ReplaceAll(log.Content, `"`, `\"`), "\n", `\n`),
					log.Timestamp.Format(time.RFC3339),
				)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", logJSON)
				if err := w.Flush(); err != nil {
					return
				}
			}
		}

		for {
			select {
			case logContent, ok := <-logChan:
				if !ok {
					return
				}
				_, err := fmt.Fprintf(w, "data: %s\n\n", logContent)
				if err != nil {
					return
				}
				if err := w.Flush(); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	})
	return nil
}

type SaveReportRequest struct {
	FinalText    string `json:"final_text"`
	QualityScore string `json:"quality_score"`
}

func (h *SessionHandler) SaveReport(c *fiber.Ctx) error {
	id := c.Params("id")
	var session models.Session
	if err := h.DB.First(&session, "id = ?", id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Сессия не найдена"})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Ошибка БД"})
	}

	req := new(SaveReportRequest)
	if err := c.BodyParser(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Неверный формат отчета"})
	}

	report := models.Report{
		SessionID:    id,
		FinalText:    req.FinalText,
		QualityScore: req.QualityScore,
	}
	if err := h.DB.Where("session_id = ?", id).Assign(report).FirstOrCreate(&report).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Не удалось сохранить отчет"})
	}

	h.DB.Model(&session).Update("status", "completed")
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"message": "Отчет успешно сохранен"})
}

func (h *SessionHandler) ListSessions(c *fiber.Ctx) error {
	var sessions []models.Session
	if err := h.DB.Order("created_at DESC").Find(&sessions).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Ошибка чтения истории"})
	}
	return c.JSON(sessions)
}

func (h *SessionHandler) ExportSession(c *fiber.Ctx) error {
	id := c.Params("id")
	var session models.Session
	if err := h.DB.Preload("Logs").Preload("Report").First(&session, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Сессия не найдена"})
	}

	exportData := map[string]interface{}{
		"session_id":   session.ID,
		"user_query":   session.UserQuery,
		"status":       session.Status,
		"created_at":   session.CreatedAt,
		"agent_logs":   session.Logs,
		"final_report": session.Report,
	}

	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=session_%s.json", id))
	c.Set("Content-Type", "application/json")
	return c.JSON(exportData)
}

func pollColabLogs(h *SessionHandler, sessionID, colabURL, taskID string) {
	offset := 0
	client := &http.Client{Timeout: 15 * time.Second}
	startTime := time.Now()

	for {
		if time.Since(startTime) > 5*time.Minute {
			log.Printf("Таймаут поллинга задачи %s (5 минут)", taskID)
			break
		}
		time.Sleep(1 * time.Second)

		reqURL := fmt.Sprintf("%s/tasks/%s/logs?offset=%d", colabURL, taskID, offset)
		req, err := http.NewRequest("GET", reqURL, nil)
		if err != nil {
			log.Printf("Ошибка создания запроса поллинга: %v", err)
			continue
		}

		resp, err := client.Do(req)
		if err != nil {
			log.Printf("Ошибка поллинга Colab (временный сбой): %v", err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != 200 {
			log.Printf("Colab вернул статус %d: %s", resp.StatusCode, string(body))
			continue
		}

		var result map[string]interface{}
		if err := json.Unmarshal(body, &result); err != nil {
			log.Printf("Ошибка парсинга JSON: %v", err)
			continue
		}

		if logs, ok := result["logs"].([]interface{}); ok {
			for _, l := range logs {
				if logMap, ok := l.(map[string]interface{}); ok {
					agentName, _ := logMap["agent_name"].(string)
					stepType, _ := logMap["step_type"].(string)
					content, _ := logMap["content"].(string)

					agentLog := models.AgentLog{
						SessionID: sessionID,
						AgentName: agentName,
						StepType:  stepType,
						Content:   content,
						Timestamp: time.Now(),
					}
					h.DB.Create(&agentLog)

					logJSON := fmt.Sprintf(`{"agent_name":"%s","step_type":"%s","content":"%s"}`,
						agentName, stepType, strings.ReplaceAll(strings.ReplaceAll(content, `"`, `\"`), "\n", `\n`))
					NewBroker.Publish(sessionID, logJSON)
				}
			}
		}

		if nextOffset, ok := result["next_offset"].(float64); ok {
			offset = int(nextOffset)
		}

		if status, ok := result["status"].(string); ok {
			if status == "completed" {
				log.Printf("Задача %s завершена", taskID)
				if finalReport, ok := result["final_report"].(string); ok && finalReport != "" {
					qualityScore, _ := result["quality_score"].(string)
					report := models.Report{
						SessionID:    sessionID,
						FinalText:    finalReport,
						QualityScore: qualityScore,
						CreatedAt:    time.Now(),
					}
					h.DB.Where("session_id = ?", sessionID).Assign(report).FirstOrCreate(&report)

					var session models.Session
					if h.DB.First(&session, "id = ?", sessionID).Error == nil {
						session.Status = "completed"
						h.DB.Save(&session)
					}
					NewBroker.Publish(sessionID, "REPORT_READY: "+finalReport)
				}
				break
			} else if status == "failed" {
				log.Printf("Задача %s завершилась с ошибкой", taskID)
				var session models.Session
				if h.DB.First(&session, "id = ?", sessionID).Error == nil {
					session.Status = "failed"
					h.DB.Save(&session)
				}
				break
			}
		}
	}
}
