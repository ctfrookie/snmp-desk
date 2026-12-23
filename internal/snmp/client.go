package snmp

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gosnmp/gosnmp"
)

type Executor interface {
	Execute(context.Context, Target, Request) []Result
}

type Client struct{}

func (Client) Execute(ctx context.Context, target Target, request Request) []Result {
	started := time.Now()
	client, err := newSession(ctx, target, request)
	if err != nil {
		return []Result{failureResult(target, request.Operation, "", err, started)}
	}
	if err := client.Connect(); err != nil {
		return []Result{failureResult(target, request.Operation, "", err, started)}
	}
	defer client.Conn.Close()

	var results []Result
	switch request.Operation {
	case "get", "getnext":
		for start := 0; start < len(request.OIDs); start += 20 {
			if ctx.Err() != nil {
				results = append(results, failureResult(target, request.Operation, "", ctx.Err(), started))
				break
			}
			end := min(start+20, len(request.OIDs))
			var packet *gosnmp.SnmpPacket
			if request.Operation == "get" {
				packet, err = client.Get(request.OIDs[start:end])
			} else {
				packet, err = client.GetNext(request.OIDs[start:end])
			}
			if err != nil {
				results = append(results, failureResult(target, request.Operation, strings.Join(request.OIDs[start:end], ", "), err, started))
				continue
			}
			if packet.Error != gosnmp.NoError {
				results = append(results, failureResult(target, request.Operation, strings.Join(request.OIDs[start:end], ", "), fmt.Errorf("SNMP 错误：%s", packet.Error), started))
				continue
			}
			for _, pdu := range packet.Variables {
				results = append(results, successResult(target, request.Operation, pdu, started))
			}
		}
	case "walk":
		for _, rootOID := range request.OIDs {
			if ctx.Err() != nil {
				results = append(results, failureResult(target, request.Operation, rootOID, ctx.Err(), started))
				break
			}
			count := 0
			truncated := false
			walkFn := func(pdu gosnmp.SnmpPDU) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if count >= request.WalkLimit {
					truncated = true
					return fmt.Errorf("walk result limit reached")
				}
				count++
				results = append(results, successResult(target, request.Operation, pdu, started))
				return nil
			}
			if target.Version == "1" {
				err = client.Walk(rootOID, walkFn)
			} else {
				err = client.BulkWalk(rootOID, walkFn)
			}
			if err != nil {
				if truncated {
					err = fmt.Errorf("已达到单个 OID 的 %d 条结果上限", request.WalkLimit)
				}
				results = append(results, failureResult(target, request.Operation, rootOID, err, started))
			}
		}
	case "set":
		pdu, err := makeSetPDU(request.OIDs[0], request.SetType, request.SetValue)
		if err != nil {
			return []Result{failureResult(target, request.Operation, request.OIDs[0], err, started)}
		}
		packet, setErr := client.Set([]gosnmp.SnmpPDU{pdu})
		if setErr != nil {
			return []Result{failureResult(target, request.Operation, request.OIDs[0], setErr, started)}
		}
		if packet.Error != gosnmp.NoError {
			return []Result{failureResult(target, request.Operation, request.OIDs[0], fmt.Errorf("SNMP 错误：%s", packet.Error), started)}
		}
		if len(packet.Variables) > 0 {
			result := successResult(target, request.Operation, packet.Variables[0], started)
			result.Value = ""
			results = append(results, result)
		} else {
			results = append(results, Result{Target: net.JoinHostPort(target.Host, fmt.Sprint(target.Port)), Host: target.Host, Port: target.Port, Version: target.Version, Operation: request.Operation, OID: request.OIDs[0], Type: request.SetType, Value: request.SetValue, Status: "success", ElapsedMS: time.Since(started).Milliseconds(), Time: time.Now().UTC().Format(time.RFC3339Nano)})
		}
	}
	return results
}

func makeSetPDU(oid, valueType, value string) (gosnmp.SnmpPDU, error) {
	pdu := gosnmp.SnmpPDU{Name: oid}
	switch valueType {
	case "Integer":
		parsed, _ := strconv.ParseInt(value, 10, 32)
		pdu.Type, pdu.Value = gosnmp.Integer, int(parsed)
	case "OctetString":
		pdu.Type, pdu.Value = gosnmp.OctetString, []byte(value)
	case "ObjectIdentifier":
		pdu.Type, pdu.Value = gosnmp.ObjectIdentifier, value
	case "IPAddress":
		pdu.Type, pdu.Value = gosnmp.IPAddress, value
	case "Counter32":
		parsed, _ := strconv.ParseUint(value, 10, 32)
		pdu.Type, pdu.Value = gosnmp.Counter32, uint32(parsed)
	case "Gauge32":
		parsed, _ := strconv.ParseUint(value, 10, 32)
		pdu.Type, pdu.Value = gosnmp.Gauge32, uint32(parsed)
	case "TimeTicks":
		parsed, _ := strconv.ParseUint(value, 10, 32)
		pdu.Type, pdu.Value = gosnmp.TimeTicks, uint32(parsed)
	case "Counter64":
		parsed, _ := strconv.ParseUint(value, 10, 64)
		pdu.Type, pdu.Value = gosnmp.Counter64, parsed
	default:
		return gosnmp.SnmpPDU{}, fmt.Errorf("不支持 SET 类型 %q", valueType)
	}
	return pdu, nil
}

func newSession(ctx context.Context, target Target, request Request) (*gosnmp.GoSNMP, error) {
	address := target.Host
	if net.ParseIP(target.Host).To4() == nil && strings.Contains(target.Host, ":") {
		address = "[" + target.Host + "]"
	}

	version := gosnmp.Version2c
	switch target.Version {
	case "1":
		version = gosnmp.Version1
	case "2c":
		version = gosnmp.Version2c
	case "3":
		version = gosnmp.Version3
	}

	client := &gosnmp.GoSNMP{
		Target:             address,
		Port:               uint16(target.Port),
		Transport:          "udp",
		Community:          target.Community,
		Version:            version,
		Context:            ctx,
		Timeout:            time.Duration(request.TimeoutMS) * time.Millisecond,
		Retries:            request.Retries,
		ExponentialTimeout: true,
		MaxOids:            gosnmp.MaxOids,
		MaxRepetitions:     10,
	}

	if target.Version == "3" {
		v3 := target.V3
		security := v3.Security
		if security == "" {
			security = "authPriv"
		}
		client.SecurityModel = gosnmp.UserSecurityModel
		usm := &gosnmp.UsmSecurityParameters{UserName: v3.Username}
		switch security {
		case "noAuthNoPriv":
			client.MsgFlags = gosnmp.NoAuthNoPriv
		case "authNoPriv":
			client.MsgFlags = gosnmp.AuthNoPriv
			protocol, ok := authProtocol(v3.AuthProtocol)
			if !ok {
				return nil, fmt.Errorf("不支持的认证算法")
			}
			usm.AuthenticationProtocol = protocol
			usm.AuthenticationPassphrase = v3.AuthPassword
		case "authPriv":
			client.MsgFlags = gosnmp.AuthPriv
			auth, ok := authProtocol(v3.AuthProtocol)
			if !ok {
				return nil, fmt.Errorf("不支持的认证算法")
			}
			privacy, ok := privProtocol(v3.PrivProtocol)
			if !ok {
				return nil, fmt.Errorf("不支持的隐私算法")
			}
			usm.AuthenticationProtocol = auth
			usm.AuthenticationPassphrase = v3.AuthPassword
			usm.PrivacyProtocol = privacy
			usm.PrivacyPassphrase = v3.PrivPassword
		default:
			return nil, fmt.Errorf("无效的 SNMPv3 安全级别")
		}
		client.SecurityParameters = usm
	}
	return client, nil
}

func authProtocol(value string) (gosnmp.SnmpV3AuthProtocol, bool) {
	switch strings.ToUpper(value) {
	case "MD5":
		return gosnmp.MD5, true
	case "SHA", "SHA1":
		return gosnmp.SHA, true
	case "SHA224":
		return gosnmp.SHA224, true
	case "SHA256":
		return gosnmp.SHA256, true
	case "SHA384":
		return gosnmp.SHA384, true
	case "SHA512":
		return gosnmp.SHA512, true
	default:
		return gosnmp.NoAuth, false
	}
}

func privProtocol(value string) (gosnmp.SnmpV3PrivProtocol, bool) {
	switch strings.ToUpper(value) {
	case "DES":
		return gosnmp.DES, true
	case "AES", "AES128":
		return gosnmp.AES, true
	case "AES192":
		return gosnmp.AES192, true
	case "AES256":
		return gosnmp.AES256, true
	default:
		return gosnmp.NoPriv, false
	}
}

func successResult(target Target, operation string, pdu gosnmp.SnmpPDU, started time.Time) Result {
	return Result{
		Target:    net.JoinHostPort(target.Host, fmt.Sprint(target.Port)),
		Host:      target.Host,
		Port:      target.Port,
		Version:   target.Version,
		Operation: operation,
		OID:       pdu.Name,
		Type:      typeName(pdu.Type),
		Value:     formatValue(pdu.Value),
		Status:    "success",
		ElapsedMS: time.Since(started).Milliseconds(),
		Time:      time.Now().UTC().Format(time.RFC3339Nano),
	}
}

func failureResult(target Target, operation, oid string, err error, started time.Time) Result {
	return Result{
		Target:    net.JoinHostPort(target.Host, fmt.Sprint(target.Port)),
		Host:      target.Host,
		Port:      target.Port,
		Version:   target.Version,
		Operation: operation,
		OID:       oid,
		Status:    "error",
		Error:     err.Error(),
		ElapsedMS: time.Since(started).Milliseconds(),
		Time:      time.Now().UTC().Format(time.RFC3339Nano),
	}
}

func typeName(value gosnmp.Asn1BER) string {
	switch value {
	case gosnmp.Integer:
		return "Integer"
	case gosnmp.OctetString:
		return "OctetString"
	case gosnmp.ObjectIdentifier:
		return "ObjectIdentifier"
	case gosnmp.IPAddress:
		return "IPAddress"
	case gosnmp.Counter32:
		return "Counter32"
	case gosnmp.Gauge32:
		return "Gauge32"
	case gosnmp.TimeTicks:
		return "TimeTicks"
	case gosnmp.Opaque:
		return "Opaque"
	case gosnmp.Counter64:
		return "Counter64"
	case gosnmp.NoSuchObject:
		return "NoSuchObject"
	case gosnmp.NoSuchInstance:
		return "NoSuchInstance"
	case gosnmp.EndOfMibView:
		return "EndOfMibView"
	default:
		return fmt.Sprintf("ASN.1(%d)", value)
	}
}

func formatValue(value any) string {
	if bytes, ok := value.([]byte); ok {
		text := string(bytes)
		if utf8.ValidString(text) && isPrintable(text) {
			return text
		}
		return "0x" + hex.EncodeToString(bytes)
	}
	return fmt.Sprint(value)
}

func isPrintable(value string) bool {
	for _, char := range value {
		if char < 0x20 && char != '\t' && char != '\n' && char != '\r' {
			return false
		}
	}
	return true
}
