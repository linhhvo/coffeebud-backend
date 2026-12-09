package websocketServer

import (
	"coffee-bud/internal/models"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type Hub struct {
	clients   map[*websocket.Conn]uuid.UUID
	mutex     sync.RWMutex
	Broadcast chan models.WebSocketPayload
}

func NewHub() *Hub {
	return &Hub{
		clients:   make(map[*websocket.Conn]uuid.UUID),
		Broadcast: make(chan models.WebSocketPayload),
	}
}

func (hub *Hub) HandleMessage() {
	for {
		// receive message from channel
		payload := <-hub.Broadcast

		// send data to the target user's clients
		hub.mutex.Lock()
		for conn, uid := range hub.clients {
			if payload.UserId != uuid.Nil && payload.UserId != uid {
				continue
			}
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteJSON(payload); err != nil {
				conn.Close()
				delete(hub.clients, conn)
			}
		}
		hub.mutex.Unlock()
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return r.Header.Get("Origin") == os.Getenv("ALLOWED_ORIGIN")
	},
}

func WebSocketHandler(hub *Hub) gin.HandlerFunc {
	return func(c *gin.Context) {
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			c.Error(fmt.Errorf("error upgrading to websocket: %v", err))
			return
		}
		// the server only reads to detect disconnects
		conn.SetReadLimit(512)

		// add new client connection
		hub.mutex.Lock()
		hub.clients[conn] = c.MustGet("userId").(uuid.UUID)
		hub.mutex.Unlock()

		var data models.WebSocketPayload

		// remove connection when client disconnects
		for {
			if err := conn.ReadJSON(&data); err != nil {
				hub.mutex.Lock()
				delete(hub.clients, conn)
				hub.mutex.Unlock()

				conn.Close()
				break
			}
		}
	}

}
