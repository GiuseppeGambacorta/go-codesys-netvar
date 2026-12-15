package netvars

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

const (
	DefaultPort    = 1202
	DefaultTimeout = 5 * time.Second
	maxUDPPacket   = 512 // Header (20) + MaxPayload (256) + margin
)

var (
	ErrClientClosed   = errors.New("netvars client is closed")
	ErrReadTimeout    = errors.New("timeout waiting for complete CODESYS NVL cycle")
	ErrSchemaMismatch = errors.New("received telegram does not match expected variable plan")
)

// Config contains network parameters and the variable schema for a Network Variable List.
type Config struct {
	CobID       uint16 // NVL List Identifier (default: 1)
	Port        int    // Local listen or destination UDP port (default: 1202)
	RemoteAddr  string // Destination IP for Send (for example "192.168.1.255" or a PLC IP)
	SendOnly    bool
	ReadTimeout time.Duration // Maximum timeout for receiving a complete cycle (default: 5s)
	Variables   []CodesysVar  // Ordered variable definitions from the GVL
}

// Client manages bidirectional CODESYS NVL communication over UDP.
type Client struct {
	cfg   Config
	plans []ChunkPlan

	conn   net.PacketConn
	dstUDP *net.UDPAddr

	mu          sync.Mutex
	sendCounter uint16
	closed      bool
}

// NewClient validates the variable schema, computes 256-byte chunks, and opens the UDP socket.
func NewClient(cfg Config) (*Client, error) {
	if cfg.CobID == 0 {
		cfg.CobID = 1
	}
	if cfg.Port == 0 {
		cfg.Port = DefaultPort
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = DefaultTimeout
	}

	plans, err := PlanChunks(cfg.Variables)
	if err != nil {
		return nil, fmt.Errorf("invalid variable schema: %w", err)
	}

	var dstAddr *net.UDPAddr
	if cfg.RemoteAddr != "" {
		dstAddr, err = net.ResolveUDPAddr("udp4", net.JoinHostPort(cfg.RemoteAddr, fmt.Sprintf("%d", cfg.Port)))
		if err != nil {
			return nil, fmt.Errorf("resolve remote address: %w", err)
		}
	}

	// ListenPacket on ":port" receives broadcast and unicast packets on the NVL port.
	listenAddr := fmt.Sprintf(":%d", cfg.Port)
	if cfg.SendOnly {
		listenAddr = ":0"
	}

	conn, err := net.ListenPacket("udp4", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("open UDP socket on %s: %w", listenAddr, err)
	}

	return &Client{
		cfg:    cfg,
		plans:  plans,
		conn:   conn,
		dstUDP: dstAddr,
	}, nil
}

// Close closes the underlying UDP socket.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.conn.Close()
}

// ReadValues waits for a complete datagram cycle for the configured CobID and returns
// all decoded values in the same order as Config.Variables.
func (c *Client) ReadValues(ctx context.Context) ([]any, error) {
	deadline := time.Now().Add(c.cfg.ReadTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := c.conn.SetReadDeadline(deadline); err != nil {
		return nil, err
	}

	result := make([]any, 0, len(c.cfg.Variables))
	expectedSubIndex := uint16(0)
	buf := make([]byte, maxUDPPacket)

	for int(expectedSubIndex) < len(c.plans) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		n, _, err := c.conn.ReadFrom(buf)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				return nil, fmt.Errorf("%w (cobID=%d, port=%d)", ErrReadTimeout, c.cfg.CobID, c.cfg.Port)
			}
			return nil, err
		}

		tg, err := UnmarshalTelegram(buf[:n])
		if err != nil {
			// Ignore non-CODESYS or malformed packets on the same port.
			continue
		}

		// Filter by CobID (other NVLs on the network use different CobIDs on the same port).
		if tg.Index != c.cfg.CobID {
			continue
		}

		// SubIndex 0 restarts a cycle when a previous datagram is lost.
		if tg.SubIndex == 0 {
			result = result[:0]
			expectedSubIndex = 0
		} else if tg.SubIndex != expectedSubIndex {
			// Out-of-sequence fragment or cycle started before listening: wait for the next SubIndex 0.
			result = result[:0]
			expectedSubIndex = 0
			continue
		}

		plan := c.plans[expectedSubIndex]
		if tg.Items != plan.ItemCount() || len(tg.Data) != plan.ByteSize {
			return nil, fmt.Errorf("%w: subIndex %d expected items=%d/bytes=%d, got items=%d/bytes=%d",
				ErrSchemaMismatch, expectedSubIndex, plan.ItemCount(), plan.ByteSize, tg.Items, len(tg.Data))
		}

		chunkValues, err := UnmarshalPayload(c.cfg.Variables[plan.StartIdx:plan.EndIdx], tg.Data)
		if err != nil {
			return nil, fmt.Errorf("decode subIndex %d: %w", expectedSubIndex, err)
		}

		result = append(result, chunkValues...)
		expectedSubIndex++
	}

	return result, nil
}

// SendValues serializes and transmits every NVL datagram to Config.RemoteAddr.
func (c *Client) SendValues(values []any) error {
	if c.dstUDP == nil {
		return errors.New("RemoteAddr must be configured to send values")
	}
	if len(values) != len(c.cfg.Variables) {
		return fmt.Errorf("%w: expected %d, got %d", ErrValueCountMismatch, len(c.cfg.Variables), len(values))
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return ErrClientClosed
	}

	for _, plan := range c.plans {
		c.sendCounter++ // uint16 naturally wraps from 65535 to 0 in Go

		payload, err := MarshalPayload(
			c.cfg.Variables[plan.StartIdx:plan.EndIdx],
			values[plan.StartIdx:plan.EndIdx],
			plan.ByteSize,
		)
		if err != nil {
			return fmt.Errorf("marshal subIndex %d: %w", plan.SubIndex, err)
		}

		tg := NewTelegram(c.cfg.CobID, plan.SubIndex, plan.ItemCount(), c.sendCounter, payload)
		packet, err := tg.MarshalBinary()
		if err != nil {
			return fmt.Errorf("marshal telegram subIndex %d: %w", plan.SubIndex, err)
		}

		if _, err := c.conn.WriteTo(packet, c.dstUDP); err != nil {
			return fmt.Errorf("send UDP subIndex %d: %w", plan.SubIndex, err)
		}
	}

	return nil
}
