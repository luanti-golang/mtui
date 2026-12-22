package bridge_test

import (
	"bytes"
	"encoding/json"
	"mtui/bridge"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

const (
	TestCommand bridge.CommandType = "test"
)

func TestBridgeSendCommand(t *testing.T) {
	b := bridge.New()
	b.SendCommand(TestCommand, nil)

	r := httptest.NewRequest("GET", "http://", nil)
	w := httptest.NewRecorder()
	b.HandleGet(w, r)
	assert.Equal(t, 200, w.Result().StatusCode)

	var cmds []*bridge.CommandRequest
	assert.NoError(t, json.NewDecoder(w.Body).Decode(&cmds))
	assert.NotNil(t, cmds)
	assert.Equal(t, 1, len(cmds))
	assert.Equal(t, TestCommand, cmds[0].Type)
}

// the remote side is offline: sending must not block and the newest commands are kept
func TestBridgeQueueFull(t *testing.T) {
	const queue_size = 1000
	const senders = 10
	b := bridge.New()

	done := make(chan struct{})
	go func() {
		defer close(done)

		// fill up the queue
		for i := 0; i < queue_size; i++ {
			assert.NoError(t, b.SendCommand(TestCommand, "old"))
		}

		// concurrent senders on the full queue
		wg := sync.WaitGroup{}
		for i := 0; i < senders; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				assert.NoError(t, b.SendCommand(TestCommand, "new"))
			}()
		}
		wg.Wait()

		assert.Equal(t, bridge.ErrTimeout, b.ExecuteCommand(TestCommand, "execute", nil, 10*time.Millisecond))
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("sending blocked on a full queue")
	}

	// remote side is back online, fetch everything
	counts := map[string]int{}
	total := 0
	last := ""
	for total < queue_size {
		w := httptest.NewRecorder()
		b.HandleGet(w, httptest.NewRequest("GET", "http://", nil))
		var cmds []*bridge.CommandRequest
		assert.NoError(t, json.NewDecoder(w.Body).Decode(&cmds))
		if len(cmds) == 0 {
			break
		}
		for _, cmd := range cmds {
			assert.NoError(t, json.Unmarshal(cmd.Data, &last))
			counts[last]++
			total++
		}
	}
	assert.Equal(t, "execute", last)
	assert.Equal(t, map[string]int{"old": queue_size - senders - 1, "new": senders, "execute": 1}, counts)
}

func TestBridgeReceiveCommand(t *testing.T) {
	b := bridge.New()
	c := b.AddHandler(TestCommand)

	var cmd *bridge.CommandResponse
	select {
	case cmd = <-c:
	default:
	}
	assert.Nil(t, cmd)

	commands := make([]*bridge.CommandRequest, 1)
	commands[0] = &bridge.CommandRequest{Type: TestCommand}
	buf, err := json.Marshal(commands)
	assert.NoError(t, err)

	r := httptest.NewRequest("POST", "http://", bytes.NewBuffer(buf))
	w := httptest.NewRecorder()

	b.HandlePost(w, r)

	cmd = <-c

	assert.Equal(t, 200, w.Result().StatusCode)
	assert.NotNil(t, cmd)
	assert.Equal(t, TestCommand, cmd.Type)
}

func TestBridgeReceiveInvalidCommand(t *testing.T) {
	b := bridge.New()

	r := httptest.NewRequest("POST", "http://", bytes.NewBuffer([]byte("blah")))
	w := httptest.NewRecorder()

	b.HandlePost(w, r)
	assert.Equal(t, 500, w.Result().StatusCode)
}

func TestBridgeExecuteCommandTimeout(t *testing.T) {
	b := bridge.New()
	resp := struct{}{}
	err := b.ExecuteCommand(TestCommand, nil, &resp, 100*time.Millisecond)
	assert.Error(t, err)
}

func TestBridgeExecuteCommand(t *testing.T) {
	b := bridge.New()
	var rx_err error

	go func() {
		rx_err = b.ExecuteCommand(TestCommand, nil, &struct{}{}, 500*time.Millisecond)
	}()

	// get command from bridge
	r := httptest.NewRequest("GET", "http://", nil)
	w := httptest.NewRecorder()
	b.HandleGet(w, r)
	assert.Equal(t, 200, w.Result().StatusCode)

	var cmds []*bridge.CommandRequest
	assert.NoError(t, json.NewDecoder(w.Body).Decode(&cmds))
	assert.NotNil(t, cmds)
	assert.Equal(t, 1, len(cmds))
	assert.Equal(t, TestCommand, cmds[0].Type)
	assert.NotNil(t, cmds[0].ID)
	assert.True(t, *cmds[0].ID > 0)

	// send response to bridge
	commands := make([]*bridge.CommandResponse, 1)
	commands[0] = &bridge.CommandResponse{Type: TestCommand, ID: cmds[0].ID}
	buf, err := json.Marshal(commands)
	assert.NoError(t, err)

	r = httptest.NewRequest("POST", "http://", bytes.NewBuffer(buf))
	w = httptest.NewRecorder()

	b.HandlePost(w, r)

	time.Sleep(200 * time.Millisecond)

	// assert result
	assert.Nil(t, rx_err)
}
