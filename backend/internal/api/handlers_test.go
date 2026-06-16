package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"multi-agent-researcher/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupTestEnv() (*fiber.App, *SessionHandler) {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		panic("Не удалось подключить тестовую БД в памяти")
	}

	db.AutoMigrate(&models.Session{}, &models.AgentLog{}, &models.Report{})

	app := fiber.New(fiber.Config{
		DisableStartupMessage: true,
	})
	handler := NewSessionHandler(db)

	app.Post("/api/v1/sessions", handler.CreateSession)
	app.Post("/api/v1/sessions/:id/logs", handler.AddAgentLog)
	app.Get("/api/v1/sessions/:id/stream", handler.StreamSessionLogs)

	return app, handler
}

func TestE2E_SessionCreationAndSSEStreaming(t *testing.T) {
	app, _ := setupTestEnv()

	// 1. Создаем тестовую сессию исследования
	reqBody := []byte(`{"query": "Тестирование архитектуры SSE"}`)
	req := httptest.NewRequest("POST", "/api/v1/sessions", bytes.NewBuffer(reqBody))
	req.Header.Set("Content-Type", "application/json")

	resp, err := app.Test(req, 3000)
	if err != nil {
		t.Fatalf("Ошибка при отправке POST /sessions: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("Ожидался статус 201 Created, получили: %d", resp.StatusCode)
	}

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	sessionID, ok := result["session_id"].(string)
	if !ok || sessionID == "" {
		t.Fatalf("Бэкенд не вернул валидный session_id")
	}

	// Запускаем Fiber на локальном порту 9999 в фоне для теста
	go func() {
		_ = app.Listen(":9999")
	}()
	time.Sleep(50 * time.Millisecond)

	// 2. Подключаемся к живому потоку
	caughtLogs := make(chan string, 10)
	errChan := make(chan error, 1)
	closeSignal := make(chan struct{})

	var streamResp *http.Response

	go func() {
		var err error
		streamResp, err = http.Get(fmt.Sprintf("http://localhost:9999/api/v1/sessions/%s/stream", sessionID))
		if err != nil {
			errChan <- err
			return
		}

		reader := bufio.NewReader(streamResp.Body)

		// Запускаем чтение в цикле, пока не получим сигнал на закрытие
		for {
			select {
			case <-closeSignal:
				_ = streamResp.Body.Close()
				return
			default:
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "data: ") {
					logContent := strings.TrimPrefix(line, "data: ")
					caughtLogs <- logContent
				}
			}
		}
	}()

	// Ждем подключения и получения стартового события "connected"
	select {
	case err := <-errChan:
		t.Fatalf("Ошибка при подключении к SSE стриму: %v", err)
	case firstLine := <-caughtLogs:
		if !strings.Contains(firstLine, "connected") {
			t.Errorf("Первое сообщение должно быть сигналом подключения, получили: %s", firstLine)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Таймаут: Стрим не вернул стартовое событие connected")
	}

	// 3. Симулируем отправку лога от ИИ-агента
	agentLogBody := []byte(`{
		"agent_name": "Planner",
		"step_type": "thought",
		"content": "Проверка связи: Тестовый лог успешно отправлен в канал"
	}`)

	logReq := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/sessions/%s/logs", sessionID), bytes.NewBuffer(agentLogBody))
	logReq.Header.Set("Content-Type", "application/json")

	logResp, err := app.Test(logReq, 3000)
	if err != nil {
		t.Fatalf("Ошибка при отправке лога агентом: %v", err)
	}
	if logResp.StatusCode != http.StatusCreated {
		t.Fatalf("Ожидался статус 201 для лога, получили: %d", logResp.StatusCode)
	}

	// 4. Проверяем, долетел ли лог в наш SSE-стрим в реальном времени
	select {
	case targetedLog := <-caughtLogs:
		expectedText := "Проверка связи: Тестовый лог успешно отправлен в канал"
		if targetedLog != expectedText {
			t.Errorf("Ожидался лог '%s', но в SSE прилетело: '%s'", expectedText, targetedLog)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Таймаут: Лог агента застрял в брокере и не дошел до SSE-стрима!")
	}

	// Закрываем клиентский стрим и тушим сервер, чтобы горутины завершились
	close(closeSignal)
	time.Sleep(10 * time.Millisecond)
	_ = app.Shutdown()
}
