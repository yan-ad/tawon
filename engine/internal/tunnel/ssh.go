package tunnel

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// Tunnel forwards a local ephemeral TCP listener over an SSH connection (and optional ProxyJump bastion)
// to a remote host:port.
type Tunnel struct {
	jumpClient *ssh.Client
	client     *ssh.Client
	listener   net.Listener
	remote     string
	cancel     context.CancelFunc
	wg         sync.WaitGroup
}

// Open establishes an SSH tunnel forwarding to remoteHost:remotePort.
// If cfg.JumpHost is specified, Tawon dials the bastion first and chains to cfg.Host through it.
func Open(ctx context.Context, cfg types.SSHConfig, remoteHost string, remotePort int) (*Tunnel, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("ssh tunnel is not enabled")
	}
	if cfg.Host == "" {
		return nil, fmt.Errorf("ssh host is required")
	}
	sshPort := cfg.Port
	if sshPort == 0 {
		sshPort = 22
	}

	authMethods, err := buildAuthMethods(cfg)
	if err != nil {
		return nil, err
	}

	targetAddr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", sshPort))
	sshCfg := &ssh.ClientConfig{
		User:            cfg.Username,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // TODO: wire ~/.ssh/known_hosts verification UI prompt
		Timeout:         10 * time.Second,
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	var (
		jumpClient *ssh.Client
		rawConn    net.Conn
	)

	if strings.TrimSpace(cfg.JumpHost) != "" {
		jumpPort := cfg.JumpPort
		if jumpPort == 0 {
			jumpPort = 22
		}
		jumpUser := strings.TrimSpace(cfg.JumpUsername)
		if jumpUser == "" {
			jumpUser = cfg.Username
		}
		jumpAddr := net.JoinHostPort(strings.TrimSpace(cfg.JumpHost), fmt.Sprintf("%d", jumpPort))
		jumpRaw, err := dialer.DialContext(ctx, "tcp", jumpAddr)
		if err != nil {
			return nil, fmt.Errorf("dial ssh jump host %s: %w", jumpAddr, err)
		}
		jumpCfg := &ssh.ClientConfig{
			User:            jumpUser,
			Auth:            authMethods,
			HostKeyCallback: ssh.InsecureIgnoreHostKey(),
			Timeout:         10 * time.Second,
		}
		jc, jchans, jreqs, err := ssh.NewClientConn(jumpRaw, jumpAddr, jumpCfg)
		if err != nil {
			_ = jumpRaw.Close()
			return nil, fmt.Errorf("ssh jump handshake %s: %w", jumpAddr, err)
		}
		jumpClient = ssh.NewClient(jc, jchans, jreqs)

		rawConn, err = jumpClient.Dial("tcp", targetAddr)
		if err != nil {
			_ = jumpClient.Close()
			return nil, fmt.Errorf("dial target ssh %s via jump host %s: %w", targetAddr, jumpAddr, err)
		}
	} else {
		rawConn, err = dialer.DialContext(ctx, "tcp", targetAddr)
		if err != nil {
			return nil, fmt.Errorf("dial ssh %s: %w", targetAddr, err)
		}
	}

	c, chans, reqs, err := ssh.NewClientConn(rawConn, targetAddr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		if jumpClient != nil {
			_ = jumpClient.Close()
		}
		return nil, fmt.Errorf("ssh handshake %s: %w", targetAddr, err)
	}
	client := ssh.NewClient(c, chans, reqs)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		if jumpClient != nil {
			_ = jumpClient.Close()
		}
		return nil, fmt.Errorf("listen local tunnel port: %w", err)
	}

	loopCtx, cancel := context.WithCancel(context.Background())
	t := &Tunnel{
		jumpClient: jumpClient,
		client:     client,
		listener:   ln,
		remote:     net.JoinHostPort(remoteHost, fmt.Sprintf("%d", remotePort)),
		cancel:     cancel,
	}

	t.wg.Add(1)
	go t.acceptLoop(loopCtx)

	return t, nil
}

// LocalHostPort returns the local forwarded host and port.
func (t *Tunnel) LocalHostPort() (string, int) {
	addr := t.listener.Addr().(*net.TCPAddr)
	return addr.IP.String(), addr.Port
}

// Close tears down the local listener and underlying SSH connections.
func (t *Tunnel) Close() error {
	t.cancel()
	errLn := t.listener.Close()
	errSSH := t.client.Close()
	var errJump error
	if t.jumpClient != nil {
		errJump = t.jumpClient.Close()
	}
	t.wg.Wait()
	if errLn != nil {
		return errLn
	}
	if errSSH != nil {
		return errSSH
	}
	return errJump
}

func (t *Tunnel) acceptLoop(ctx context.Context) {
	defer t.wg.Done()
	for {
		localConn, err := t.listener.Accept()
		if err != nil {
			return
		}
		t.wg.Add(1)
		go func(lc net.Conn) {
			defer t.wg.Done()
			defer lc.Close()

			remoteConn, err := t.client.Dial("tcp", t.remote)
			if err != nil {
				return
			}
			defer remoteConn.Close()

			done := make(chan struct{}, 2)
			go func() {
				_, _ = io.Copy(remoteConn, lc)
				done <- struct{}{}
			}()
			go func() {
				_, _ = io.Copy(lc, remoteConn)
				done <- struct{}{}
			}()

			select {
			case <-ctx.Done():
			case <-done:
			}
		}(localConn)
	}
}

func buildAuthMethods(cfg types.SSHConfig) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if cfg.PrivateKeyPath != "" {
		path := expandHome(cfg.PrivateKeyPath)
		keyBytes, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read ssh private key %q: %w", path, err)
		}
		var signer ssh.Signer
		if cfg.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(cfg.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(keyBytes)
		}
		if err != nil {
			return nil, fmt.Errorf("parse ssh private key: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if cfg.Password != "" {
		methods = append(methods, ssh.Password(cfg.Password))
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("ssh requires either a private key or password")
	}
	return methods, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
