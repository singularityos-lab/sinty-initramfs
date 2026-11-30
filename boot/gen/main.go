package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
)

func key(name string) (ed25519.PublicKey, ed25519.PrivateKey) {
	seed := sha256.Sum256([]byte(name))
	priv := ed25519.NewKeyFromSeed(seed[:])
	return priv.Public().(ed25519.PublicKey), priv
}

type cert struct {
	Version       int    `json:"version"`
	SigningPubkey string `json:"signing_pubkey"`
	IssuedAt      string `json:"issued_at"`
	NotAfter      string `json:"not_after"`
}

type bundle struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	Hash         string `json:"hash"`
	VerityHash   string `json:"verity_hash,omitempty"`
	HashTreeURL  string `json:"hashtree_url,omitempty"`
	HashTreeHash string `json:"hashtree_hash,omitempty"`
	Version      int    `json:"version"`
}

type manifest struct {
	Version         string   `json:"version"`
	VerityHash      string   `json:"rootfs_verity_hash,omitempty"`
	RootFSURL       string   `json:"rootfs_url"`
	RootFSHash      string   `json:"rootfs_hash"`
	KernelcacheURL  string   `json:"kernelcache_url"`
	KernelcacheHash string   `json:"kernelcache_hash"`
	FirmwareBundles []bundle `json:"firmware_bundles,omitempty"`
}

const hash = "16ee0d030537868fa8d19653365f33c207009a0df0e74359338945efc99ec6f5"

func write(dir, name string, data []byte) {
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		panic(err)
	}
}

func main() {
	rootPub, rootPriv := key("root")
	signPub, signPriv := key("signing")
	_, otherPriv := key("other")
	make := func(dir, notAfter string, certKey ed25519.PrivateKey, bundles []bundle, tamper bool) {
		c, _ := json.Marshal(cert{3, base64.StdEncoding.EncodeToString(signPub), "2026-01-01T00:00:00Z", notAfter})
		m, _ := json.Marshal(manifest{"v400", "", "https://x/rootfs.erofs", hash, "https://x/kc.efi", hash, bundles})
		sig := ed25519.Sign(signPriv, m)
		if tamper {
			m = append(m[:len(m)-1], ' ', '}')
		}
		write(dir, "root.pub", rootPub)
		write(dir, "fw-signing-cert-active.json", c)
		write(dir, "fw-signing-cert-active.json.sig", ed25519.Sign(certKey, c))
		write(dir, "fw-manifest-active.json", m)
		write(dir, "fw-manifest-active.json.sig", sig)
	}
	good := []bundle{
		{Name: "wifi", URL: "https://x/wifi.img", Hash: hash, VerityHash: hash, HashTreeURL: "https://x/wifi.hash", HashTreeHash: hash, Version: 7},
		{Name: "plain", URL: "https://x/plain.img", Hash: hash, Version: 2},
	}
	base := "../tests/testdata/trust/"
	make(base+"good", "2030-01-01T00:00:00Z", rootPriv, good, false)
	make(base+"expired", "2026-06-01T00:00:00+02:00", rootPriv, good, false)
	make(base+"wrong-root", "2030-01-01T00:00:00Z", otherPriv, good, false)
	make(base+"tampered", "2030-01-01T00:00:00Z", rootPriv, good, true)
	make(base+"no-expiry", "", rootPriv, good, false)
	anchors(rootPub, rootPriv, signPub, signPriv)
	if len(os.Args) == 4 {
		vmRelease(os.Args[1], os.Args[2], os.Args[3], rootPub, rootPriv, signPub, signPriv)
	}
	if len(os.Args) == 5 && os.Args[1] == "fw" {
		vmFirmware(os.Args[2], os.Args[3], os.Args[4], rootPub, rootPriv, signPub, signPriv)
	}
}

// vmRelease writes, under dir, what an anchor boot of a real image needs:
// the test root key and boot/rootfs with the deployment record and the
// signed copy of the release.
func vmRelease(dir, version, verity string, rootPub ed25519.PublicKey, rootPriv ed25519.PrivateKey, signPub ed25519.PublicKey, signPriv ed25519.PrivateKey) {
	c, _ := json.Marshal(cert{3, base64.StdEncoding.EncodeToString(signPub), "2026-01-01T00:00:00Z", "2030-01-01T00:00:00Z"})
	m, _ := json.Marshal(manifest{version, verity, "https://x/rootfs.erofs", hash, "https://x/kc.efi", hash, nil})
	write(dir, "root.pub", rootPub)
	rootfs := dir + "/boot/rootfs"
	write(rootfs, "deployment.json", []byte(`{"rootfs":{"current":"`+version+`","pending":""}}`))
	d := rootfs + "/release/" + version
	write(d, "manifest.json", m)
	write(d, "manifest.json.sig", ed25519.Sign(signPriv, m))
	write(d, "signing-cert.json", c)
	write(d, "signing-cert.json.sig", ed25519.Sign(rootPriv, c))
}

const other = "2222222222222222222222222222222222222222222222222222222222222222"

// anchors writes data partitions as an anchor boot sees them: the deployment
// record, the boot state and the signed copy of each release.
func anchors(rootPub ed25519.PublicKey, rootPriv ed25519.PrivateKey, signPub ed25519.PublicKey, signPriv ed25519.PrivateKey) {
	base := "../tests/testdata/anchor/"
	release := func(dir, version, verity string) {
		c, _ := json.Marshal(cert{3, base64.StdEncoding.EncodeToString(signPub), "2026-01-01T00:00:00Z", "2030-01-01T00:00:00Z"})
		m, _ := json.Marshal(manifest{version, verity, "https://x/rootfs.erofs", hash, "https://x/kc.efi", hash, nil})
		d := dir + "/rootfs/release/" + version
		write(d, "manifest.json", m)
		write(d, "manifest.json.sig", ed25519.Sign(signPriv, m))
		write(d, "signing-cert.json", c)
		write(d, "signing-cert.json.sig", ed25519.Sign(rootPriv, c))
	}
	setup := func(name, deployment, state string) string {
		dir := base + name
		write(dir, "root.pub", rootPub)
		write(dir+"/rootfs", "deployment.json", []byte(deployment))
		write(dir+"/esp", "boot-state", []byte(state))
		return dir
	}
	stable := setup("stable", `{"rootfs":{"current":"v400","pending":""}}`, "target=active\ntrial=0\nattempts=0\n")
	release(stable, "v400", hash)
	trial := setup("trial", `{"rootfs":{"current":"v400","pending":"v401"}}`, "target=next\ntrial=1\nattempts=2\n")
	release(trial, "v400", hash)
	release(trial, "v401", other)
	spent := setup("spent", `{"rootfs":{"current":"v400","pending":"v401"}}`, "target=next\ntrial=1\nattempts=0\n")
	release(spent, "v400", hash)
	release(spent, "v401", other)
	nohash := setup("no-hash", `{"rootfs":{"current":"v400","pending":""}}`, "target=active\n")
	release(nohash, "v400", "")
	setup("no-release", `{"rootfs":{"current":"v400","pending":""}}`, "target=active\n")
	setup("empty", `{"rootfs":{"current":"","pending":""}}`, "target=active\n")
	renamed := setup("renamed", `{"rootfs":{"current":"v399","pending":""}}`, "target=active\n")
	release(renamed, "v400", hash)
	os.Rename(renamed+"/rootfs/release/v400", renamed+"/rootfs/release/v399")
}

// vmFirmware writes into dir the signed anchor of one firmware bundle.
func vmFirmware(dir, name, verity string, rootPub ed25519.PublicKey, rootPriv ed25519.PrivateKey, signPub ed25519.PublicKey, signPriv ed25519.PrivateKey) {
	c, _ := json.Marshal(cert{3, base64.StdEncoding.EncodeToString(signPub), "2026-01-01T00:00:00Z", "2030-01-01T00:00:00Z"})
	bundles := []bundle{{Name: name, URL: "https://x/fw.img", Hash: hash, VerityHash: verity, HashTreeURL: "https://x/fw.hash", HashTreeHash: hash, Version: 1}}
	m, _ := json.Marshal(manifest{"v378", "", "https://x/rootfs.erofs", hash, "https://x/kc.efi", hash, bundles})
	write(dir, "fw-signing-cert-active.json", c)
	write(dir, "fw-signing-cert-active.json.sig", ed25519.Sign(rootPriv, c))
	write(dir, "fw-manifest-active.json", m)
	write(dir, "fw-manifest-active.json.sig", ed25519.Sign(signPriv, m))
}
