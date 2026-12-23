package ping

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"snmpdesk/internal/snmp"
)

const (
	DefaultTimeout = 1000 * time.Millisecond
	MinTimeout     = 250 * time.Millisecond
	MaxTimeout     = 5000 * time.Millisecond
	MaxHosts       = 1024
	MaxWorkers     = 128
)

var probePayload = []byte("snmpdesk-icmp-echo-payload-000001")

type Request struct {
	Hosts     []string `json:"hosts"`
	TimeoutMs int      `json:"timeoutMs,omitempty"`
}

type Result struct {
	Host      string `json:"host"`
	Reachable bool   `json:"reachable"`
	RTTMs     int64  `json:"rttMs,omitempty"`
	Error     string `json:"error,omitempty"`
}

type Report struct {
	Results     []Result `json:"results"`
	Total       int      `json:"total"`
	Reachable   int      `json:"reachable"`
	Unreachable int      `json:"unreachable"`
	TimeoutMs   int      `json:"timeoutMs"`
}

// NormalizeHosts expands explicitly supplied CIDR ranges and validates each
// resulting host. It only works on user-provided targets and enforces the same
// bounded host count as the SNMP request path.
func NormalizeHosts(entries []string) ([]string, error) {
	if len(entries) == 0 || len(entries) > snmp.MaxTargets {
		return nil, fmt.Errorf("目标数量必须在 1 到 %d 之间", snmp.MaxTargets)
	}
	targets := make([]snmp.Target, len(entries))
	for i, entry := range entries {
		targets[i] = snmp.Target{Host: strings.TrimSpace(entry)}
	}
	expanded, err := snmp.ExpandCIDRTargets(targets)
	if err != nil {
		return nil, err
	}
	if len(expanded) > snmp.MaxTargets {
		return nil, fmt.Errorf("CIDR 展开后超过 %d 个目标上限", snmp.MaxTargets)
	}
	seen := make(map[string]struct{}, len(expanded))
	hosts := make([]string, 0, len(expanded))
	for _, target := range expanded {
		host := strings.TrimSpace(target.Host)
		if err := snmp.ValidateHost(host); err != nil {
			return nil, fmt.Errorf("目标 %q：%w", host, err)
		}
		if _, ok := seen[host]; ok {
			continue
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
	}
	if len(hosts) == 0 {
		return nil, fmt.Errorf("请至少填写一个有效目标")
	}
	if len(hosts) > MaxHosts {
		return nil, fmt.Errorf("ICMP Ping 单次最多检测 %d 个目标，请缩小地址段或分批检测", MaxHosts)
	}
	return hosts, nil
}

// Run probes hosts concurrently and returns results in input order.
func Run(ctx context.Context, hosts []string, timeout time.Duration) []Result {
	results := make([]Result, len(hosts))
	if len(hosts) == 0 {
		return results
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	workers := MaxWorkers
	if len(hosts) < workers {
		workers = len(hosts)
	}
	indices := make(chan int, len(hosts))
	for i := range hosts {
		indices <- i
	}
	close(indices)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range indices {
				results[i] = Probe(ctx, hosts[i], timeout)
			}
		}()
	}
	wg.Wait()
	return results
}

func Probe(ctx context.Context, host string, timeout time.Duration) Result {
	result := Result{Host: host}
	if err := ctx.Err(); err != nil {
		result.Error = "检测已取消"
		return result
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	rtt, err := probe(ctx, host, timeout)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Reachable = true
	result.RTTMs = rtt.Milliseconds()
	return result
}

// BuildReport aggregates probe results for API responses.
func BuildReport(results []Result, timeout time.Duration) Report {
	report := Report{Results: results, Total: len(results), TimeoutMs: int(timeout / time.Millisecond)}
	for _, result := range results {
		if result.Reachable {
			report.Reachable++
		} else {
			report.Unreachable++
		}
	}
	return report
}

func resolveTargetIP(ctx context.Context, host string) (net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return ip, nil
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("主机名解析已取消")
		}
		return nil, fmt.Errorf("主机名解析失败: %v", err)
	}
	var fallback net.IP
	for _, address := range addresses {
		ip := net.IP(address.AsSlice())
		if ip.To4() != nil {
			return ip, nil
		}
		if fallback == nil {
			fallback = ip
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, fmt.Errorf("主机名未解析到可用地址")
}

func statusMessage(status uint32) string {
	switch status {
	case 11002:
		return "目标网络不可达 (ICMP)"
	case 11003:
		return "目标主机不可达 (ICMP)"
	case 11004:
		return "传输中 TTL 过期 (ICMP)"
	case 11005:
		return "重定向到网络 (ICMP)"
	case 11006:
		return "重定向到主机 (ICMP)"
	case 11010:
		return "ICMP 请求超时"
	case 11018:
		return "目标地址错误 (ICMP)"
	default:
		return fmt.Sprintf("ICMP 返回异常状态 (%d)", status)
	}
}
