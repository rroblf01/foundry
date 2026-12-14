package mysql

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"testing"
	"time"
)

func readTestPacket(reader io.Reader) ([]byte, byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return nil, 0, err
	}
	length := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, 0, err
	}
	return payload, header[3], nil
}

func writeTestPacket(writer io.Writer, seq byte, payload []byte) error {
	header := []byte{byte(len(payload)), byte(len(payload) >> 8), byte(len(payload) >> 16), seq}
	if _, err := writer.Write(header); err != nil {
		return err
	}
	_, err := writer.Write(payload)
	return err
}

func testHandshakePayload(plugin string, salt []byte, capabilities uint32, tlsEnabled bool) []byte {
	if tlsEnabled {
		capabilities |= clientSSL
	}
	capabilities |= clientProtocol41 | clientConnectWithDB | clientTransactions | clientSecureConnection | clientPluginAuth
	payload := []byte{0x0a}
	payload = append(payload, []byte("8.0.0-test")...)
	payload = append(payload, 0)
	payload = append(payload, 1, 0, 0, 0) // connection id
	payload = append(payload, salt[:8]...)
	payload = append(payload, 0)
	payload = append(payload, byte(capabilities), byte(capabilities>>8))
	payload = append(payload, 45)
	payload = append(payload, 0x02, 0x00)
	payload = append(payload, byte(capabilities>>16), byte(capabilities>>24))
	payload = append(payload, 21)
	payload = append(payload, make([]byte, 10)...)
	second := make([]byte, 13)
	copy(second, salt[8:20])
	payload = append(payload, second...)
	payload = append(payload, []byte(plugin)...)
	payload = append(payload, 0)
	return payload
}

func startTestServer(t *testing.T, handle func(net.Conn) error) (int, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	done := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer connection.Close()
		_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
		done <- handle(connection)
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	return port, done
}

func cachingSha2Server(t *testing.T, password string, fast bool, key *rsa.PrivateKey, configuredKey bool) (int, <-chan error) {
	t.Helper()
	salt := []byte("12345678901234567890")
	pemKey := ""
	if key != nil {
		der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
		if err != nil {
			t.Fatal(err)
		}
		pemKey = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	}
	return startTestServer(t, func(connection net.Conn) error {
		if err := writeTestPacket(connection, 0, testHandshakePayload("caching_sha2_password", salt, 0, false)); err != nil {
			return err
		}
		response, _, err := readTestPacket(connection)
		if err != nil {
			return err
		}
		if len(response) < 32 {
			return errors.New("short handshake response")
		}
		if fast {
			if err := writeTestPacket(connection, 2, []byte{0x01, 0x03}); err != nil {
				return err
			}
			return finishAuthAndPing(connection, 3)
		}
		if err := writeTestPacket(connection, 2, []byte{0x01, 0x04}); err != nil {
			return err
		}
		packet, _, err := readTestPacket(connection)
		if err != nil {
			return err
		}
		if !configuredKey {
			if len(packet) != 1 || packet[0] != 0x02 {
				return fmt.Errorf("expected public key request, got %x", packet)
			}
			if err := writeTestPacket(connection, 4, append([]byte{0x01}, []byte(pemKey)...)); err != nil {
				return err
			}
			packet, _, err = readTestPacket(connection)
			if err != nil {
				return err
			}
		}
		plain, err := rsa.DecryptOAEP(sha1.New(), rand.Reader, key, packet, nil)
		if err != nil {
			return fmt.Errorf("decrypt password: %w", err)
		}
		for i := range plain {
			plain[i] ^= salt[i%len(salt)]
		}
		if string(plain) != password+"\x00" {
			return fmt.Errorf("decrypted password = %q", plain)
		}
		return finishAuthAndPing(connection, 5)
	})
}

func finishAuthAndPing(connection net.Conn, seq byte) error {
	if err := writeTestPacket(connection, seq, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00}); err != nil {
		return err
	}
	query, _, err := readTestPacket(connection)
	if err != nil {
		return err
	}
	if len(query) == 0 || query[0] != 0x0e {
		return fmt.Errorf("expected COM_PING, got %x", query)
	}
	return writeTestPacket(connection, 1, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00})
}

func TestCachingSha2FullAuthRSA(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	port, done := cachingSha2Server(t, "secret", false, key, false)
	pool, err := Open(context.Background(), Config{Host: "127.0.0.1", Port: port, User: "user", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCachingSha2FullAuthConfiguredKey(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	port, done := cachingSha2Server(t, "secret", false, key, true)
	pool, err := Open(context.Background(), Config{
		Host: "127.0.0.1", Port: port, User: "user", Password: "secret", PublicKey: &key.PublicKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCachingSha2FastAuth(t *testing.T) {
	port, done := cachingSha2Server(t, "secret", true, nil, false)
	pool, err := Open(context.Background(), Config{Host: "127.0.0.1", Port: port, User: "user", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func testCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return certificate, pool
}

func tlsServer(t *testing.T, certificate tls.Certificate, supportTLS bool, connections int) (int, <-chan error) {
	t.Helper()
	salt := []byte("abcdefghijklmnopqrst")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	done := make(chan error, 1)
	go func() {
		var firstErr error
		for i := 0; i < connections; i++ {
			connection, err := listener.Accept()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				break
			}
			_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
			err = func() error {
				defer connection.Close()
				if err := writeTestPacket(connection, 0, testHandshakePayload("mysql_native_password", salt, 0, supportTLS)); err != nil {
					return err
				}
				if supportTLS {
					sslRequest, _, err := readTestPacket(connection)
					if err != nil {
						return err
					}
					if len(sslRequest) != 32 {
						return fmt.Errorf("SSLRequest length = %d", len(sslRequest))
					}
					capabilities := uint32(sslRequest[0]) | uint32(sslRequest[1])<<8 | uint32(sslRequest[2])<<16 | uint32(sslRequest[3])<<24
					if capabilities&clientSSL == 0 {
						return errors.New("client did not request TLS")
					}
					tlsConn := tls.Server(connection, &tls.Config{Certificates: []tls.Certificate{certificate}})
					if err := tlsConn.Handshake(); err != nil {
						return err
					}
					defer tlsConn.Close()
					response, _, err := readTestPacket(tlsConn)
					if err != nil {
						return err
					}
					if len(response) < 32 {
						return errors.New("short handshake response over TLS")
					}
					if err := writeTestPacket(tlsConn, 3, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00}); err != nil {
						return err
					}
					ping, _, err := readTestPacket(tlsConn)
					if err != nil {
						return err
					}
					if len(ping) == 0 || ping[0] != 0x0e {
						return fmt.Errorf("expected COM_PING over TLS, got %x", ping)
					}
					return writeTestPacket(tlsConn, 1, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00})
				}
				response, _, err := readTestPacket(connection)
				if err != nil || len(response) < 32 {
					return errors.New("short handshake response")
				}
				return writeTestPacket(connection, 1, []byte{0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00})
			}()
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
		done <- firstErr
	}()
	return listener.Addr().(*net.TCPAddr).Port, done
}

func TestTLSRequire(t *testing.T) {
	certificate, _ := testCertificate(t)
	port, done := tlsServer(t, certificate, true, 1)
	pool, err := Open(context.Background(), Config{
		Host: "127.0.0.1", Port: port, User: "user", TLSMode: "require",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTLSVerifyFull(t *testing.T) {
	certificate, roots := testCertificate(t)
	port, done := tlsServer(t, certificate, true, 1)
	pool, err := Open(context.Background(), Config{
		Host: "127.0.0.1", Port: port, User: "user",
		TLSMode:   "verify-full",
		TLSConfig: &tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTLSRequiredButUnsupported(t *testing.T) {
	port, done := tlsServer(t, tls.Certificate{}, false, 1)
	if _, err := Open(context.Background(), Config{
		Host: "127.0.0.1", Port: port, User: "user", TLSMode: "require",
	}); err == nil {
		t.Fatal("TLS was requested but the server does not support it")
	}
	<-done
}

func TestParsePublicKeyErrors(t *testing.T) {
	if _, err := ParsePublicKey([]byte("not pem")); err == nil {
		t.Fatal("invalid PEM accepted")
	}
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	pkcs1 := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	parsed, err := ParsePublicKey(pkcs1)
	if err != nil || parsed.N.Cmp(key.N) != 0 {
		t.Fatalf("PKCS1 key parse = %v", err)
	}
}
