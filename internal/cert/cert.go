// Package cert は、PC の組が共有する合言葉と、iPhone に信頼させる証明書を作る。
package cert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"

	"localdesk/internal/ids"
)

const HostName = "localdesk.local"

// Group は、PC どうしで共有する合言葉と証明書の発行元を持つ。
type Group struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
	CACert []byte `json:"caCert"`
	CAKey  []byte `json:"caKey"`
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

func cidr(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

var lanRanges = []*net.IPNet{
	cidr("10.0.0.0/8"), cidr("172.16.0.0/12"), cidr("192.168.0.0/16"),
	cidr("169.254.0.0/16"), cidr("100.64.0.0/10"), cidr("127.0.0.0/8"),
}

func NewGroup() (Group, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Group{}, err
	}
	id := ids.New(10)
	// iPhone に信頼させる発行元なので、鍵が漏れても共有フォルダの名前と LAN のアドレス以外の
	// 証明書を作れないように、使える範囲を証明書そのものに書いて絞る。
	t := &x509.Certificate{
		SerialNumber:                serial(),
		Subject:                     pkix.Name{CommonName: "LocalDesk " + id[:4], Organization: []string{"LocalDesk"}},
		NotBefore:                   time.Now().Add(-24 * time.Hour),
		NotAfter:                    time.Now().AddDate(10, 0, 0),
		IsCA:                        true,
		BasicConstraintsValid:       true,
		MaxPathLenZero:              true,
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         []string{HostName},
		PermittedIPRanges:           lanRanges,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if err != nil {
		return Group{}, err
	}
	kb, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return Group{}, err
	}
	return Group{ID: id, Secret: ids.New(32), CACert: der, CAKey: kb}, nil
}

func (g Group) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	if c, err := x509.ParseCertificate(g.CACert); err == nil {
		p.AddCert(c)
	}
	return p
}

func (g Group) Leaf(ips []net.IP) (*tls.Certificate, error) {
	ca, err := x509.ParseCertificate(g.CACert)
	if err != nil {
		return nil, err
	}
	cak, err := x509.ParseECPrivateKey(g.CAKey)
	if err != nil {
		return nil, err
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	var ok []net.IP
	for _, ip := range ips {
		if IsLAN(ip) {
			ok = append(ok, ip)
		}
	}
	t := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: HostName},
		NotBefore:    time.Now().Add(-24 * time.Hour),
		NotAfter:     time.Now().AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{HostName},
		IPAddresses:  ok,
	}
	der, err := x509.CreateCertificate(rand.Reader, t, ca, &k.PublicKey, cak)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der, g.CACert}, PrivateKey: k}, nil
}

func IsLAN(ip net.IP) bool {
	for _, n := range lanRanges {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// Profile は、iPhone に発行元を登録するための構成プロファイルを返す。
func (g Group) Profile() []byte {
	sum := sha256.Sum256(g.CACert)
	uuid := func(i int) string {
		h := hex.EncodeToString(sum[i : i+16])
		return strings.ToUpper(fmt.Sprintf("%s-%s-%s-%s-%s", h[:8], h[8:12], h[12:16], h[16:20], h[20:]))
	}
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>PayloadContent</key><array><dict>
<key>PayloadCertificateFileName</key><string>localdesk.cer</string>
<key>PayloadContent</key><data>%s</data>
<key>PayloadDescription</key><string>LocalDesk への接続を暗号化します</string>
<key>PayloadDisplayName</key><string>LocalDesk の証明書</string>
<key>PayloadIdentifier</key><string>local.localdesk.ca.%s</string>
<key>PayloadType</key><string>com.apple.security.root</string>
<key>PayloadUUID</key><string>%s</string>
<key>PayloadVersion</key><integer>1</integer>
</dict></array>
<key>PayloadDescription</key><string>同じ Wi-Fi の中の LocalDesk（localdesk.local）だけで使う証明書です。</string>
<key>PayloadDisplayName</key><string>LocalDesk</string>
<key>PayloadIdentifier</key><string>local.localdesk.profile.%s</string>
<key>PayloadType</key><string>Configuration</string>
<key>PayloadUUID</key><string>%s</string>
<key>PayloadVersion</key><integer>1</integer>
</dict></plist>
`, base64.StdEncoding.EncodeToString(g.CACert), g.ID, uuid(0), g.ID, uuid(16))
}
