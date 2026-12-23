package snmp

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

const (
	MaxTargets       = 10000
	MaxOIDs          = 30
	MaxWalkResults   = 500
	MaxConcurrency   = 32
	MaxTimeoutMS     = 15000
	MaxRetries       = 3
	MaxResultsPerJob = 20000
)

var oidPattern = regexp.MustCompile(`^\.?[0-9]+(?:\.[0-9]+)*$`)
var dnsLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

type V3Credentials struct {
	Username     string `json:"username"`
	Security     string `json:"securityLevel"`
	AuthProtocol string `json:"authProtocol"`
	AuthPassword string `json:"authPassword"`
	PrivProtocol string `json:"privProtocol"`
	PrivPassword string `json:"privPassword"`
}

type Target struct {
	Host      string        `json:"host"`
	Port      int           `json:"port"`
	Version   string        `json:"version"`
	Community string        `json:"community,omitempty"`
	V3        V3Credentials `json:"v3,omitempty"`
}

type Request struct {
	Targets      []Target `json:"targets"`
	OIDs         []string `json:"oids"`
	Operation    string   `json:"operation"`
	Concurrency  int      `json:"concurrency"`
	TimeoutMS    int      `json:"timeoutMs"`
	Retries      int      `json:"retries"`
	WalkLimit    int      `json:"walkLimit"`
	SetEnabled   bool     `json:"setEnabled,omitempty"`
	SetConfirmed bool     `json:"setConfirmed,omitempty"`
	SetType      string   `json:"setType,omitempty"`
	SetValue     string   `json:"setValue,omitempty"`
}

type Result struct {
	Target    string `json:"target"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	Version   string `json:"version"`
	Operation string `json:"operation"`
	OID       string `json:"oid"`
	Type      string `json:"type,omitempty"`
	Value     string `json:"value,omitempty"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	ElapsedMS int64  `json:"elapsedMs"`
	Time      string `json:"time"`
}

func (r *Request) NormalizeAndValidate() error {
	if len(r.Targets) == 0 || len(r.Targets) > MaxTargets {
		return fmt.Errorf("目标数量必须在 1 到 %d 之间", MaxTargets)
	}
	expanded, err := ExpandCIDRTargets(r.Targets)
	if err != nil {
		return err
	}
	r.Targets = expanded
	if len(r.Targets) > MaxTargets {
		return fmt.Errorf("CIDR 展开后共有 %d 个目标，超过 %d 个目标的上限", len(r.Targets), MaxTargets)
	}
	if len(r.OIDs) == 0 || len(r.OIDs) > MaxOIDs {
		return fmt.Errorf("OID 数量必须在 1 到 %d 之间", MaxOIDs)
	}
	if r.Operation == "" {
		r.Operation = "get"
	}
	switch r.Operation {
	case "get", "getnext", "walk", "set":
	default:
		return fmt.Errorf("暂不支持操作 %q", r.Operation)
	}
	if r.Concurrency == 0 {
		r.Concurrency = 8
	}
	if r.Concurrency < 1 || r.Concurrency > MaxConcurrency {
		return fmt.Errorf("并发数必须在 1 到 %d 之间", MaxConcurrency)
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 2000
	}
	if r.TimeoutMS < 250 || r.TimeoutMS > MaxTimeoutMS {
		return fmt.Errorf("超时必须在 250 到 %d 毫秒之间", MaxTimeoutMS)
	}
	if r.Retries < 0 || r.Retries > MaxRetries {
		return fmt.Errorf("重试次数必须在 0 到 %d 之间", MaxRetries)
	}
	if r.WalkLimit == 0 {
		r.WalkLimit = 100
	}
	if r.WalkLimit < 1 || r.WalkLimit > MaxWalkResults {
		return fmt.Errorf("Walk 单个 OID 的结果上限必须在 1 到 %d 之间", MaxWalkResults)
	}
	if r.Operation == "walk" && len(r.Targets)*len(r.OIDs)*(r.WalkLimit+1) > MaxResultsPerJob {
		return fmt.Errorf("按当前目标、OID 和 Walk 上限估算，任务可能超过 %d 条结果；请减少目标/OID 数或调低 Walk 上限", MaxResultsPerJob)
	}
	if r.Operation == "set" {
		if !r.SetEnabled || !r.SetConfirmed {
			return fmt.Errorf("SET 默认关闭；请显式启用并在界面确认写入操作")
		}
		if len(r.Targets) != 1 || len(r.OIDs) != 1 {
			return fmt.Errorf("为避免误修改，SET 当前仅允许单个目标和单个 OID")
		}
		if err := validateSetValue(r.SetType, r.SetValue); err != nil {
			return err
		}
		r.Retries = 0
	}

	for i := range r.OIDs {
		r.OIDs[i] = strings.TrimSpace(r.OIDs[i])
		if len(r.OIDs[i]) > 128 || !oidPattern.MatchString(r.OIDs[i]) {
			return fmt.Errorf("OID %q 格式无效：请使用数字形式，例如 .1.3.6.1.2.1.1.1.0", r.OIDs[i])
		}
	}
	for i := range r.Targets {
		t := &r.Targets[i]
		t.Host = strings.TrimSpace(t.Host)
		if err := validateHost(t.Host); err != nil {
			return fmt.Errorf("目标 %d：%w", i+1, err)
		}
		if t.Port == 0 {
			t.Port = 161
		}
		if t.Port < 1 || t.Port > 65535 {
			return fmt.Errorf("目标 %s 的端口无效", t.Host)
		}
		switch strings.ToLower(t.Version) {
		case "1", "v1":
			t.Version = "1"
		case "2c", "v2c":
			t.Version = "2c"
		case "3", "v3":
			t.Version = "3"
		default:
			return fmt.Errorf("目标 %s 的 SNMP 版本无效", t.Host)
		}
		if t.Version != "3" && strings.TrimSpace(t.Community) == "" {
			return fmt.Errorf("目标 %s 需要填写 community", t.Host)
		}
		if t.Version == "3" {
			if err := validateV3(t.V3); err != nil {
				return fmt.Errorf("目标 %s：%w", t.Host, err)
			}
		}
	}
	return nil
}

func validateSetValue(valueType, value string) error {
	switch valueType {
	case "Integer":
		if _, err := strconv.ParseInt(value, 10, 32); err != nil {
			return fmt.Errorf("Integer 值必须是 32 位有符号整数")
		}
	case "OctetString":
		if len(value) > 4096 {
			return fmt.Errorf("OctetString 值不能超过 4096 字节")
		}
	case "ObjectIdentifier":
		if len(value) > 128 || !oidPattern.MatchString(value) {
			return fmt.Errorf("ObjectIdentifier 值必须使用数字 OID 格式")
		}
	case "IPAddress":
		if address, err := netip.ParseAddr(value); err != nil || !address.Is4() {
			return fmt.Errorf("IPAddress 值必须是 IPv4 地址")
		}
	case "Counter32", "Gauge32", "TimeTicks":
		if _, err := strconv.ParseUint(value, 10, 32); err != nil {
			return fmt.Errorf("%s 值必须是 32 位无符号整数", valueType)
		}
	case "Counter64":
		if _, err := strconv.ParseUint(value, 10, 64); err != nil {
			return fmt.Errorf("Counter64 值必须是 64 位无符号整数")
		}
	default:
		return fmt.Errorf("不支持 SET 类型 %q", valueType)
	}
	return nil
}

// ValidateHost validates a single explicitly supplied IP address or hostname.
func ValidateHost(host string) error {
	return validateHost(host)
}

func validateHost(host string) error {
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "/\\@?#") {
		return fmt.Errorf("主机地址无效")
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabelPattern.MatchString(label) {
			return fmt.Errorf("主机地址无效：请填写单个 IP 或主机名，不支持网段扫描")
		}
	}
	return nil
}

// ExpandCIDRTargets expands only explicitly supplied, bounded IPv4/IPv6 ranges.
// IPv4 network and broadcast addresses are excluded for prefixes /0 through /30.
func ExpandCIDRTargets(targets []Target) ([]Target, error) {
	expanded := make([]Target, 0, len(targets))
	for _, target := range targets {
		host := strings.TrimSpace(target.Host)
		prefix, err := netip.ParsePrefix(host)
		if err != nil {
			expanded = append(expanded, target)
			if len(expanded) > MaxTargets {
				return nil, fmt.Errorf("目标数量超过 %d 个的上限", MaxTargets)
			}
			continue
		}
		prefix = prefix.Masked()
		address := prefix.Addr()
		last := address
		var broadcast netip.Addr
		if address.Is4() && prefix.Bits() <= 30 {
			last = last.Next()
			bytes := address.As4()
			for bit := prefix.Bits(); bit < 32; bit++ {
				bytes[bit/8] |= 1 << (7 - uint(bit%8))
			}
			broadcast = netip.AddrFrom4(bytes)
		}
		for last.IsValid() && prefix.Contains(last) {
			if broadcast.IsValid() && last == broadcast {
				break
			}
			expanded = append(expanded, Target{Host: last.String(), Port: target.Port, Version: target.Version, Community: target.Community, V3: target.V3})
			if len(expanded) > MaxTargets {
				return nil, fmt.Errorf("CIDR %s 展开后超过 %d 个目标上限；请拆分网段或缩小范围", host, MaxTargets)
			}
			last = last.Next()
		}
	}
	return expanded, nil
}

func validateV3(v V3Credentials) error {
	if strings.TrimSpace(v.Username) == "" {
		return fmt.Errorf("SNMPv3 用户名不能为空")
	}
	if v.Security == "" {
		v.Security = "authPriv"
	}
	switch v.Security {
	case "noAuthNoPriv":
		return nil
	case "authNoPriv":
		if len(v.AuthPassword) < 8 {
			return fmt.Errorf("SNMPv3 认证口令至少需要 8 个字符")
		}
		if _, ok := authProtocol(v.AuthProtocol); !ok {
			return fmt.Errorf("SNMPv3 认证算法不支持")
		}
	case "authPriv":
		if len(v.AuthPassword) < 8 || len(v.PrivPassword) < 8 {
			return fmt.Errorf("SNMPv3 认证和隐私口令至少需要 8 个字符")
		}
		if _, ok := authProtocol(v.AuthProtocol); !ok {
			return fmt.Errorf("SNMPv3 认证算法不支持")
		}
		if _, ok := privProtocol(v.PrivProtocol); !ok {
			return fmt.Errorf("SNMPv3 隐私算法不支持")
		}
	default:
		return fmt.Errorf("SNMPv3 安全级别无效")
	}
	return nil
}
