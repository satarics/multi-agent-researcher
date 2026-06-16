package main

import (
	"log"
	"multi-agent-researcher/backend/internal/api"
	"multi-agent-researcher/backend/internal/storage"
	"os"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

func main() {
	log.Println("Инициализация бэкенда Multi-Agent Researcher...")

	db := storage.InitDB()

	app := fiber.New(fiber.Config{
		AppName: "Multi-Agent Researcher v1.0",
	})

	app.Use(cors.New())

	staticDir := "./web"
	if _, err := os.Stat(staticDir); os.IsNotExist(err) {
		staticDir = "../web"
	}
	log.Printf("Точка раздачи статического фронтенда: %s", staticDir)

	app.Static("/", staticDir)

	app.Get("/", func(c *fiber.Ctx) error {
		indexPath := staticDir + "/index.html"
		if _, err := os.Stat(indexPath); err == nil {
			return c.SendFile(indexPath)
		}
		return c.Status(fiber.StatusNotFound).SendString("Файл index.html не найден в директории статики")
	})

	sessionHandler := api.NewSessionHandler(db)

	apiGroup := app.Group("/api/v1")
	{
		apiGroup.Post("/sessions", sessionHandler.CreateSession)
		apiGroup.Get("/sessions", sessionHandler.ListSessions)
		apiGroup.Get("/sessions/:id", sessionHandler.GetSession)
		apiGroup.Get("/sessions/:id/stream", sessionHandler.StreamSessionLogs)
		apiGroup.Get("/sessions/:id/export", sessionHandler.ExportSession)
		apiGroup.Post("/sessions/:id/logs", sessionHandler.AddAgentLog)
		apiGroup.Post("/sessions/:id/status", sessionHandler.UpdateSessionStatus)
		apiGroup.Post("/sessions/:id/report", sessionHandler.SaveReport)
	}

	app.Get("/status", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status":  "alive",
			"storage": "sqlite_connected",
		})
	})

	log.Println("Сервер запущен на http://localhost:8080")
	if err := app.Listen(":8080"); err != nil {
		log.Fatalf("Ошибка запуска сервера: %v", err)
	}
}
