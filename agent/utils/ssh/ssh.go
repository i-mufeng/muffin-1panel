package ssh

import (
	"fmt"
	"net"
	"os"
	"os/user"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type ConnInfo struct {
	User        string        `json:"user"`
	Addr        string        `json:"addr"`
	Port        int           `json:"port"`
	AuthMode    string        `json:"authMode"`
	Password    string        `json:"password"`
	PrivateKey  []byte        `json:"privateKey"`
	PassPhrase  []byte        `json:"passPhrase"`
	DialTimeOut time.Duration `json:"dialTimeOut"`
}

type SSHClient struct {
	Client *gossh.Client `json:"client"`
}

func NewClient(c ConnInfo) (*SSHClient, error) {
	config := &gossh.ClientConfig{}
	config.SetDefaults()

	addr := net.JoinHostPort(c.Addr, fmt.Sprintf("%d", c.Port))
	config.User = c.User
	if c.AuthMode == "password" {
		config.Auth = []gossh.AuthMethod{gossh.Password(c.Password)}
	} else if c.AuthMode == "passwordless" {
		current, err := user.Current()
		if err != nil {
			return nil, err
		}
		signers, err := loadRemoteSigners(current.HomeDir)
		if err != nil {
			return nil, err
		}
		config.Auth = []gossh.AuthMethod{gossh.PublicKeys(signers...)}
	} else {
		signer, err := makePrivateKeySigner(c.PrivateKey, c.PassPhrase)
		if err != nil {
			return nil, err
		}
		config.Auth = []gossh.AuthMethod{gossh.PublicKeys(signer)}
	}
	if c.DialTimeOut == 0 {
		c.DialTimeOut = 5 * time.Second
	}
	config.Timeout = c.DialTimeOut

	if trustFile, enabled := os.LookupEnv("MUFFIN_SSH_KNOWN_HOSTS"); enabled {
		verify, err := knownhosts.New(trustFile)
		if err != nil {
			return nil, fmt.Errorf("load SSH host trust store: %w", err)
		}
		// Prefer the modern host key already recorded by OpenSSH.
		config.HostKeyAlgorithms = append([]string{gossh.KeyAlgoED25519},
			gossh.SupportedAlgorithms().HostKeys...)
		config.HostKeyCallback = verify
	} else {
		config.HostKeyCallback = gossh.InsecureIgnoreHostKey()
	}
	proto := "tcp"
	if strings.Contains(c.Addr, ":") {
		proto = "tcp6"
	}
	client, err := gossh.Dial(proto, addr, config)
	if err != nil {
		if strings.Contains(err.Error(), "ssh: unable to authenticate,") {
			return nil, buserr.New("ErrSSHAuth")
		}
		return nil, err
	}
	return &SSHClient{Client: client}, nil
}

func (c *SSHClient) Close() {
	_ = c.Client.Close()
}

func makePrivateKeySigner(privateKey []byte, passPhrase []byte) (gossh.Signer, error) {
	if len(passPhrase) != 0 {
		return gossh.ParsePrivateKeyWithPassphrase(privateKey, passPhrase)
	}
	return gossh.ParsePrivateKey(privateKey)
}
