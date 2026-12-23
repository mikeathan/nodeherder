package main

import (
	"bufio"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// maxRTSPBodyBytes bounds SDP and other RTSP response bodies.
const maxRTSPBodyBytes = 1 << 20

type RTSPStreamResult struct {
	Path         string   `json:"path"`
	OK           bool     `json:"ok"`
	Status       string   `json:"status,omitempty"`
	Auth         string   `json:"auth,omitempty"`
	RequiresAuth bool     `json:"requiresAuth,omitempty"`
	Codecs       []string `json:"codecs,omitempty"`
	Resolution   string   `json:"resolution,omitempty"`
	Video        bool     `json:"video,omitempty"`
	Audio        bool     `json:"audio,omitempty"`
	Error        string   `json:"error,omitempty"`
}

func probeRTSPStream(host string, port int, path, user, password string) RTSPStreamResult {
	result := RTSPStreamResult{Path: path}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", address, 4*time.Second)
	if err != nil {
		result.Error = "connect failed: " + err.Error()
		return result
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(6 * time.Second))

	reader := bufio.NewReader(conn)
	uri := fmt.Sprintf("rtsp://%s:%d%s", host, port, path)
	cseq := 1

	status, headers, body, err := rtspRequest(conn, reader, &cseq, "DESCRIBE", uri, map[string]string{"Accept": "application/sdp"})
	if err != nil {
		result.Error = "describe failed: " + err.Error()
		return result
	}
	if status == 401 {
		result.RequiresAuth = true
		result.Auth = preferredAuth(headers)
		auth := authHeader(headers, "DESCRIBE", uri, user, password)
		if auth == "" {
			result.Status = "401 Unauthorized (credentials required)"
			return result
		}
		status, headers, body, err = rtspRequest(conn, reader, &cseq, "DESCRIBE", uri, map[string]string{
			"Accept":        "application/sdp",
			"Authorization": auth,
		})
		if err != nil {
			result.Error = "describe auth failed: " + err.Error()
			return result
		}
	}

	result.Status = fmt.Sprintf("%d", status)
	if status != 200 {
		result.Error = fmt.Sprintf("describe returned %d", status)
		if status == 401 || status == 403 {
			result.RequiresAuth = true
		}
		return result
	}

	result.OK = true
	parseSDP(body, &result)
	return result
}

func rtspRequest(conn net.Conn, reader *bufio.Reader, cseq *int, method, uri string, headers map[string]string) (int, textproto.MIMEHeader, string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: nodeherder-camera-lab\r\n", method, uri, *cseq)
	*cseq++
	for key, value := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", key, value)
	}
	b.WriteString("\r\n")
	if _, err := conn.Write([]byte(b.String())); err != nil {
		return 0, nil, "", err
	}

	return readRTSPResponse(reader)
}

func readRTSPResponse(reader *bufio.Reader) (int, textproto.MIMEHeader, string, error) {
	statusLine, err := reader.ReadString('\n')
	if err != nil {
		return 0, nil, "", err
	}
	fields := strings.Fields(strings.TrimSpace(statusLine))
	if len(fields) < 2 {
		return 0, nil, "", fmt.Errorf("invalid RTSP status line")
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, nil, "", err
	}
	mime, err := textproto.NewReader(reader).ReadMIMEHeader()
	if err != nil {
		return 0, nil, "", err
	}

	var body string
	if length, err := strconv.Atoi(mime.Get("Content-Length")); err == nil && length > 0 {
		if length > maxRTSPBodyBytes {
			return status, mime, "", fmt.Errorf("RTSP body too large: %d bytes", length)
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return status, mime, "", err
		}
		body = string(buf)
	}
	return status, mime, body, nil
}

type headerValues interface {
	Values(string) []string
}

func preferredAuth(headers headerValues) string {
	for _, value := range headers.Values("WWW-Authenticate") {
		lower := strings.ToLower(value)
		if strings.HasPrefix(lower, "digest") || strings.HasPrefix(lower, "basic") {
			if idx := strings.Index(value, " "); idx > 0 {
				return strings.TrimSpace(strings.SplitN(value[:idx], ",", 2)[0])
			}
		}
	}
	return ""
}

func authHeader(headers headerValues, method, uri, user, password string) string {
	if user == "" || password == "" {
		return ""
	}
	var basic, digest string
	for _, value := range headers.Values("WWW-Authenticate") {
		lower := strings.ToLower(strings.TrimSpace(value))
		switch {
		case strings.HasPrefix(lower, "digest ") && digest == "":
			digest = digestAuthorization(value, method, uri, user, password)
		case strings.HasPrefix(lower, "basic") && basic == "":
			basic = "Basic " + basicToken(user, password)
		}
	}
	// Basic exposes the password on the LAN, so use it only without Digest.
	if digest != "" {
		return digest
	}
	return basic
}

func digestAuthorization(challenge, method, uri, user, password string) string {
	params := parseAuthParams(strings.TrimSpace(challenge[len("Digest "):]))
	realm := params["realm"]
	nonce := params["nonce"]
	opaque := params["opaque"]
	algorithm := params["algorithm"]

	hashFn := md5Hash
	if strings.EqualFold(algorithm, "SHA-256") {
		hashFn = sha256Hash
	}

	ha1 := hashFn(user + ":" + realm + ":" + password)
	ha2 := hashFn(method + ":" + uri)
	var response string
	fields := []string{
		fmt.Sprintf(`username="%s"`, user),
		fmt.Sprintf(`realm="%s"`, realm),
		fmt.Sprintf(`nonce="%s"`, nonce),
		fmt.Sprintf(`uri="%s"`, uri),
	}
	qop := selectQOP(params["qop"])
	if qop != "" {
		cnonceBytes := make([]byte, 8)
		_, _ = rand.Read(cnonceBytes)
		cnonce := hex.EncodeToString(cnonceBytes)
		nc := "00000001"
		response = hashFn(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qop + ":" + ha2)
		fields = append(fields,
			fmt.Sprintf(`response="%s"`, response),
			"qop="+qop,
			"nc="+nc,
			fmt.Sprintf(`cnonce="%s"`, cnonce),
		)
	} else {
		response = hashFn(ha1 + ":" + nonce + ":" + ha2)
		fields = append(fields, fmt.Sprintf(`response="%s"`, response))
	}
	if algorithm != "" {
		fields = append(fields, "algorithm="+algorithm)
	}
	if opaque != "" {
		fields = append(fields, fmt.Sprintf(`opaque="%s"`, opaque))
	}
	return "Digest " + strings.Join(fields, ", ")
}

func parseAuthParams(input string) map[string]string {
	params := map[string]string{}
	for len(input) > 0 {
		input = strings.TrimLeft(input, " ,")
		eq := strings.IndexByte(input, '=')
		if eq < 0 {
			break
		}
		key := strings.ToLower(strings.TrimSpace(input[:eq]))
		input = input[eq+1:]
		var value string
		if strings.HasPrefix(input, `"`) {
			input = input[1:]
			end := strings.IndexByte(input, '"')
			if end < 0 {
				value = input
				input = ""
			} else {
				value = input[:end]
				input = input[end+1:]
			}
		} else {
			end := strings.IndexByte(input, ',')
			if end < 0 {
				value = input
				input = ""
			} else {
				value = input[:end]
				input = input[end+1:]
			}
			value = strings.TrimSpace(value)
		}
		params[key] = value
	}
	return params
}

func selectQOP(qop string) string {
	for _, part := range strings.Split(qop, ",") {
		if strings.EqualFold(strings.TrimSpace(part), "auth") {
			return "auth"
		}
	}
	return ""
}

func md5Hash(value string) string {
	sum := md5.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func sha256Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func basicToken(user, password string) string {
	return base64Encode(user + ":" + password)
}

func parseSDP(sdp string, result *RTSPStreamResult) {
	for _, rawLine := range strings.Split(sdp, "\n") {
		line := strings.TrimSpace(rawLine)
		switch {
		case strings.HasPrefix(line, "m=video"):
			result.Video = true
		case strings.HasPrefix(line, "m=audio"):
			result.Audio = true
		case strings.HasPrefix(line, "a=rtpmap:"):
			parts := strings.SplitN(strings.TrimPrefix(line, "a=rtpmap:"), " ", 2)
			if len(parts) == 2 {
				codec := strings.SplitN(strings.TrimSpace(parts[1]), "/", 2)[0]
				if codec != "" {
					result.Codecs = appendUnique(result.Codecs, strings.ToUpper(codec))
				}
			}
		case strings.HasPrefix(line, "a=framesize:"):
			parts := strings.Fields(strings.TrimPrefix(line, "a=framesize:"))
			if len(parts) == 2 && result.Resolution == "" {
				result.Resolution = strings.ReplaceAll(parts[1], "-", "x")
			}
		case strings.HasPrefix(line, "a=x-dimensions:"):
			parts := strings.Split(strings.TrimPrefix(line, "a=x-dimensions:"), ",")
			if len(parts) == 2 && result.Resolution == "" {
				result.Resolution = strings.TrimSpace(parts[0]) + "x" + strings.TrimSpace(parts[1])
			}
		case strings.HasPrefix(line, "a=cliprect:"):
			parts := strings.Split(strings.TrimPrefix(line, "a=cliprect:"), ",")
			if len(parts) >= 4 && result.Resolution == "" {
				result.Resolution = strings.TrimSpace(parts[2]) + "x" + strings.TrimSpace(parts[3])
			}
		}
	}
}

func appendUnique(items []string, value string) []string {
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}
