package main

import (
	"encoding/base64"
	"errors"
	"net"
	"strconv"
	"time"
)

func dialTCP(host string, port int) (net.Conn, error) {
	return net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 3*time.Second)
}

func base64Encode(value string) string {
	return base64.StdEncoding.EncodeToString([]byte(value))
}

func errString(value string) error {
	return errors.New(value)
}
