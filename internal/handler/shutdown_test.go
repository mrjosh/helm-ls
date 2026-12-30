package handler

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.lsp.dev/jsonrpc2"
)

func TestShutdownRespondsBeforeExit(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	done := make(chan struct{})
	go func() {
		StartHandler(serverConn)
		close(done)
	}()

	send := func(msg string) {
		_, err := fmt.Fprintf(clientConn, "Content-Length: %d\r\n\r\n%s", len(msg), msg)
		require.NoError(t, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, clientConn.SetDeadline(time.Now().Add(5*time.Second)))

	send(`{"jsonrpc":"2.0","id":2,"method":"shutdown"}`)

	msg, _, err := jsonrpc2.NewStream(clientConn).Read(ctx)
	require.NoError(t, err, "no response to shutdown")
	response, ok := msg.(*jsonrpc2.Response)
	require.True(t, ok, "expected a response, got %T", msg)
	assert.Equal(t, jsonrpc2.NewNumberID(2), response.ID())
	assert.NoError(t, response.Err())

	select {
	case <-done:
		t.Fatal("the connection was closed before the exit notification")
	default:
	}

	send(`{"jsonrpc":"2.0","method":"exit"}`)

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the server did not stop after the exit notification")
	}
}
