package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
)

const gib = int64(1 << 30)

var version = "dev"
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type config struct {
	bind                             string
	port                             int
	token, dir                       string
	maxUpload                        int64
	noBrowser, readOnly, showVersion bool
}

func parseConfig(args []string, output io.Writer) (config, error) {
	var c config
	var maxGiB int64
	flags := flag.NewFlagSet("lan-share", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&c.bind, "bind", "0.0.0.0", "IPv4 address to listen on")
	flags.IntVar(&c.port, "port", 0, "TCP port (0 = random, otherwise 1024-65535)")
	flags.StringVar(&c.token, "token", "", "optional URL-safe access token (letters, digits, _ or -)")
	flags.StringVar(&c.dir, "dir", "", "shared directory (default: ~/LANShare)")
	flags.Int64Var(&maxGiB, "max-upload-gib", 32, "maximum multipart request size in GiB")
	flags.BoolVar(&c.noBrowser, "no-browser", false, "do not open the browser on startup")
	flags.BoolVar(&c.readOnly, "read-only", false, "disable uploads")
	flags.BoolVar(&c.showVersion, "version", false, "print version and exit")
	if err := flags.Parse(args); err != nil {
		return c, err
	}
	if flags.NArg() != 0 {
		return c, errors.New("unexpected positional arguments")
	}
	if c.showVersion {
		return c, nil
	}
	ip := net.ParseIP(c.bind)
	if ip == nil || ip.To4() == nil || c.bind != ip.To4().String() {
		return c, errors.New("--bind must be an IPv4 address")
	}
	if c.port != 0 && (c.port < 1024 || c.port > 65535) {
		return c, errors.New("--port must be 0 or between 1024 and 65535")
	}
	if c.token != "" && !tokenPattern.MatchString(c.token) {
		return c, errors.New("--token must contain 1-128 URL-safe characters (A-Z, a-z, 0-9, _ or -)")
	}
	if maxGiB < 1 || maxGiB > 1024 {
		return c, errors.New("--max-upload-gib must be between 1 and 1024")
	}
	c.maxUpload = maxGiB * gib
	if c.dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return c, fmt.Errorf("home directory: %w", err)
		}
		c.dir = filepath.Join(home, "LANShare")
	}
	var err error
	c.dir, err = filepath.Abs(c.dir)
	return c, err
}

func (c config) basePath() string {
	if c.token == "" {
		return "/"
	}
	return "/s/" + c.token + "/"
}
