//go:build !android

package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/gorilla/websocket"
)

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpMessage struct {
	ID        int             `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
}

type cdpEvent struct {
	Method    string
	SessionID string
	Params    json.RawMessage
}

type cdpClient struct {
	conn *websocket.Conn

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int
	pending map[int]chan cdpMessage

	events chan cdpEvent

	done     chan struct{}
	doneOnce sync.Once
	readErr  error
}

func newCDP(wsURL string) (*cdpClient, error) {
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("браузер: подключение к CDP: %w", err)
	}
	c := &cdpClient{
		conn:    conn,
		pending: make(map[int]chan cdpMessage),
		events:  make(chan cdpEvent, 4096),
		done:    make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpClient) readLoop() {
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			c.shutdown(err)
			return
		}
		var msg cdpMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.ID != 0 {
			c.mu.Lock()
			ch := c.pending[msg.ID]
			delete(c.pending, msg.ID)
			c.mu.Unlock()
			if ch != nil {
				select {
				case ch <- msg:
				default:
				}
			}
			continue
		}
		if msg.Method == "" {
			continue
		}
		event := cdpEvent{Method: msg.Method, SessionID: msg.SessionID, Params: msg.Params}
		select {
		case c.events <- event:
		default:
		}
	}
}

func (c *cdpClient) shutdown(err error) {
	c.doneOnce.Do(func() {
		c.readErr = err
		close(c.done)
	})
}

func (c *cdpClient) close() {
	_ = c.conn.Close()
	c.shutdown(errors.New("соединение закрыто"))
}

func (c *cdpClient) err() error {
	if c.readErr != nil {
		return c.readErr
	}
	return errors.New("соединение закрыто")
}

func (c *cdpClient) call(ctx context.Context, method string, params any, sessionID string, out any) error {
	if params == nil {
		params = struct{}{}
	}
	payload, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("cdp %s: %w", method, err)
	}

	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan cdpMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	msg := cdpMessage{ID: id, Method: method, Params: payload, SessionID: sessionID}
	data, err := json.Marshal(msg)
	if err != nil {
		c.removePending(id)
		return fmt.Errorf("cdp %s: %w", method, err)
	}

	c.writeMu.Lock()
	err = c.conn.WriteMessage(websocket.TextMessage, data)
	c.writeMu.Unlock()
	if err != nil {
		c.removePending(id)
		return fmt.Errorf("cdp %s: %w", method, err)
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return fmt.Errorf("cdp %s: %s", method, resp.Error.Message)
		}
		if out != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return fmt.Errorf("cdp %s: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	case <-c.done:
		c.removePending(id)
		return fmt.Errorf("cdp %s: %w", method, c.err())
	}
}

func (c *cdpClient) removePending(id int) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}
