package api

import (
	"sync"
)

// Broker управляет подписками на логи сессий в памяти
type Broker struct {
	mu          sync.RWMutex
	subscribers map[string][]chan string // session_id -> список каналов клиентов
}

var NewBroker = &Broker{
	subscribers: make(map[string][]chan string),
}

// Subscribe создает канал для получения логов конкретной сессии
func (b *Broker) Subscribe(sessionID string) chan string {
	b.mu.Lock()
	defer b.mu.Unlock()

	ch := make(chan string, 10) // буферизованный канал, чтобы не блокировать отправку
	b.subscribers[sessionID] = append(b.subscribers[sessionID], ch)
	return ch
}

// Unsubscribe закрывает и удаляет канал при отключении клиента
func (b *Broker) Unsubscribe(sessionID string, ch chan string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	channels := b.subscribers[sessionID]
	for i, c := range channels {
		if c == ch {
			close(c)
			// Удаляем элемент из слайса
			b.subscribers[sessionID] = append(channels[:i], channels[i+1:]...)
			break
		}
	}

	if len(b.subscribers[sessionID]) == 0 {
		delete(b.subscribers, sessionID)
	}
}

// Publish отправляет лог всем, кто слушает данную сессию
func (b *Broker) Publish(sessionID string, content string) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if channels, filter := b.subscribers[sessionID]; filter {
		for _, ch := range channels {
			// Отправляем в неблокирующем режиме, чтобы медленный клиент не вешал бэкенд
			select {
			case ch <- content:
			default:
			}
		}
	}
}
