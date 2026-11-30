package game

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type Client struct {
	addr           string
	password       string
	dialTimeout    time.Duration
	commandTimeout time.Duration
	mu             sync.Mutex
	conn           net.Conn
	reader         *bufio.Reader
}

func NewClient(addr, password string, dialTimeout, commandTimeout time.Duration) *Client {
	if dialTimeout <= 0 {
		dialTimeout = 5 * time.Second
	}
	if commandTimeout <= 0 {
		commandTimeout = 10 * time.Second
	}
	return &Client{
		addr:           addr,
		password:       password,
		dialTimeout:    dialTimeout,
		commandTimeout: commandTimeout,
	}
}

func (c *Client) Addr() string {
	return c.addr
}

func (c *Client) Reconfigure(addr, password string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.addr = addr
	c.password = password
	c.closeLocked()
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
	return nil
}

func (c *Client) closeLocked() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
		c.reader = nil
	}
}

func (c *Client) Ping(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureLocked(ctx); err != nil {
		return err
	}
	return nil
}

func (c *Client) Send(ctx context.Context, command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", apperr.New(apperr.CodeValidationFailed, "指令不能为空")
	}
	if strings.ContainsAny(command, "\r\n") {
		return "", apperr.New(apperr.CodeCommandNotAllowed, "指令不能包含换行")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureLocked(ctx); err != nil {
		return "", err
	}
	deadline := time.Now().Add(c.commandTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := c.conn.SetDeadline(deadline); err != nil {
		c.closeLocked()
		return "", apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 连接异常", err)
	}
	if _, err := c.conn.Write([]byte(command + "\r\n")); err != nil {
		c.closeLocked()
		return "", apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 指令发送失败", err)
	}
	output, err := c.readLocked(400 * time.Millisecond)
	if err != nil {
		c.closeLocked()
		return output, err
	}
	return output, nil
}

func (c *Client) ensureLocked(ctx context.Context) error {
	if c.conn != nil {
		return nil
	}
	dialer := net.Dialer{Timeout: c.dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return apperr.Wrap(apperr.CodeTelnetUnavailable, "无法连接游戏 Telnet（"+c.addr+"）。若服务器已在运行，请到「健康检测」点「一键开启 Telnet」；面板启动服务器时会自动写入。", err).
			WithDetails(map[string]any{"addr": c.addr})
	}
	c.conn = conn
	c.reader = bufio.NewReader(conn)
	if err := conn.SetReadDeadline(time.Now().Add(1200 * time.Millisecond)); err != nil {
		c.closeLocked()
		return apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 连接异常", err)
	}
	banner, _ := c.readLocked(600 * time.Millisecond)
	if c.password != "" {
		if err := conn.SetDeadline(time.Now().Add(c.commandTimeout)); err != nil {
			c.closeLocked()
			return apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 连接异常", err)
		}
		if _, err := conn.Write([]byte(c.password + "\r\n")); err != nil {
			c.closeLocked()
			return apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 鉴权失败", err)
		}
		response, err := c.readLocked(400 * time.Millisecond)
		if err != nil {
			c.closeLocked()
			return err
		}
		if strings.Contains(strings.ToLower(response), "incorrect") || strings.Contains(response, "denied") {
			c.closeLocked()
			return apperr.New(apperr.CodeTelnetUnavailable, "Telnet 密码错误")
		}
	}
	_ = banner
	return nil
}

func (c *Client) readLocked(idle time.Duration) (string, error) {
	if c.reader == nil {
		return "", apperr.New(apperr.CodeTelnetUnavailable, "Telnet 连接已断开")
	}
	var builder strings.Builder
	buffer := make([]byte, 4096)
	for {
		if err := c.conn.SetReadDeadline(time.Now().Add(idle)); err != nil {
			return builder.String(), apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 连接异常", err)
		}
		count, err := c.reader.Read(buffer)
		if count > 0 {
			builder.Write(buffer[:count])
		}
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				return builder.String(), nil
			}
			if builder.Len() > 0 {
				return builder.String(), nil
			}
			return "", apperr.Wrap(apperr.CodeTelnetUnavailable, "Telnet 读取失败", err)
		}
	}
}
