package traps

import (
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gosnmp/gosnmp"
)

const MaxEvents = 1000

type Variable struct {
	OID   string `json:"oid"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

type Event struct {
	ID        uint64     `json:"id"`
	Source    string     `json:"source"`
	Version   string     `json:"version"`
	PDUType   string     `json:"pduType"`
	Community string     `json:"community,omitempty"`
	Received  time.Time  `json:"receivedAt"`
	Variables []Variable `json:"variables"`
}

type Manager struct {
	mu        sync.RWMutex
	listener  *gosnmp.TrapListener
	bind      string
	community string
	events    []Event
	nextID    uint64
	dropped   uint64
	lastError string
}

type Status struct {
	Running   bool   `json:"running"`
	Bind      string `json:"bind"`
	Version   string `json:"version"`
	Community string `json:"community,omitempty"`
	Count     int    `json:"count"`
	Dropped   uint64 `json:"dropped"`
	Error     string `json:"error,omitempty"`
}

func NewManager() *Manager { return &Manager{events: make([]Event, 0)} }

func (m *Manager) Start(bind, community string) error {
	bind = strings.TrimSpace(bind)
	community = strings.TrimSpace(community)
	if err := validateBind(bind); err != nil {
		return err
	}
	if community == "" || len(community) > 1024 {
		return fmt.Errorf("接收 v1/v2c Trap 必须配置 community（最多 1024 字节）")
	}

	m.mu.Lock()
	if m.listener != nil {
		m.mu.Unlock()
		return fmt.Errorf("Trap 接收器已经运行")
	}
	m.mu.Unlock()

	listener := gosnmp.NewTrapListener()
	listener.Params = &gosnmp.GoSNMP{
		Version: gosnmp.Version2c,
		Logger:  gosnmp.NewLogger(log.New(io.Discard, "", 0)),
	}
	listener.OnNewTrap = func(packet *gosnmp.SnmpPacket, source *net.UDPAddr) {
		if packet.Version == gosnmp.Version3 || len(packet.Community) != len(community) || subtle.ConstantTimeCompare([]byte(packet.Community), []byte(community)) != 1 {
			return
		}
		m.appendEvent(packet, source)
	}
	errCh := make(chan error, 1)
	go func() {
		err := listener.Listen(bind)
		errCh <- err
		if err != nil {
			m.mu.Lock()
			if m.listener == listener {
				m.listener = nil
				m.bind = ""
				m.community = ""
				m.lastError = "Trap 接收器已停止: " + err.Error()
			}
			m.mu.Unlock()
		}
	}()
	select {
	case <-listener.Listening():
	case err := <-errCh:
		return fmt.Errorf("启动 Trap 接收器失败: %w", err)
	case <-time.After(3 * time.Second):
		listener.Close()
		return fmt.Errorf("启动 Trap 接收器超时")
	}
	select {
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("启动 Trap 接收器失败: %w", err)
		}
	default:
	}

	m.mu.Lock()
	if m.listener != nil {
		m.mu.Unlock()
		listener.Close()
		return fmt.Errorf("Trap 接收器已经运行")
	}
	m.listener = listener
	m.bind = bind
	m.community = community
	m.lastError = ""
	m.mu.Unlock()
	return nil
}

func (m *Manager) Stop() {
	m.mu.Lock()
	listener := m.listener
	m.listener = nil
	m.bind = ""
	m.community = ""
	m.mu.Unlock()
	if listener != nil {
		listener.Close()
	}
}

func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	status := Status{Running: m.listener != nil, Bind: m.bind, Version: "v1/v2c", Count: int(m.nextID), Dropped: m.dropped, Error: m.lastError}
	if status.Running {
		status.Community = "已配置（不回显）"
	}
	return status
}

func (m *Manager) Events(limit int) []Event {
	if limit < 1 || limit > MaxEvents {
		limit = MaxEvents
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	start := max(0, len(m.events)-limit)
	events := make([]Event, len(m.events)-start)
	copy(events, m.events[start:])
	return events
}

func (m *Manager) Clear() {
	m.mu.Lock()
	m.events = m.events[:0]
	m.dropped = 0
	m.mu.Unlock()
}

func (m *Manager) appendEvent(packet *gosnmp.SnmpPacket, source *net.UDPAddr) {
	if source == nil || packet == nil {
		return
	}
	version := "v2c"
	if packet.Version == gosnmp.Version1 {
		version = "v1"
	}
	pduType := pduName(packet.PDUType)
	event := Event{
		Source:    source.String(),
		Version:   version,
		PDUType:   pduType,
		Community: "已验证（不记录）",
		Received:  time.Now().UTC(),
		Variables: make([]Variable, 0, len(packet.Variables)),
	}
	for _, pdu := range packet.Variables {
		event.Variables = append(event.Variables, Variable{OID: pdu.Name, Type: fmt.Sprint(pdu.Type), Value: formatValue(pdu.Value)})
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	event.ID = m.nextID
	if len(m.events) == MaxEvents {
		copy(m.events, m.events[1:])
		m.events[len(m.events)-1] = event
		m.dropped++
		return
	}
	m.events = append(m.events, event)
}

func pduName(value gosnmp.PDUType) string {
	switch value {
	case gosnmp.Trap:
		return "SNMPv1 Trap"
	case gosnmp.SNMPv2Trap:
		return "SNMPv2 Trap"
	case gosnmp.InformRequest:
		return "Inform"
	default:
		return fmt.Sprintf("PDU(%d)", value)
	}
}

func validateBind(bind string) error {
	host, portText, err := net.SplitHostPort(bind)
	if err != nil || net.ParseIP(host) == nil {
		return fmt.Errorf("Trap 绑定地址必须是显式 IP:端口，例如 0.0.0.0:1162 或 192.0.2.10:1162")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1024 || port > 65535 {
		return fmt.Errorf("Trap 端口必须在 1024 到 65535 之间；UDP 162 请通过容器/系统端口映射到高位端口")
	}
	return nil
}

func formatValue(value any) string {
	if data, ok := value.([]byte); ok {
		if len(data) > 512 {
			data = data[:512]
			return fmt.Sprintf("%q…（已截断）", string(data))
		}
		return fmt.Sprintf("%q", string(data))
	}
	text := fmt.Sprint(value)
	if len(text) > 512 {
		return text[:512] + "…（已截断）"
	}
	return text
}
