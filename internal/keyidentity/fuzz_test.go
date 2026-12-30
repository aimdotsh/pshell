package keyidentity

import "testing"

const malformedPPK = "PuTTY-User-Key-File-2: ssh-ed25519\nEncryption: none\nPublic-Lines: 1\nAAAA\nPrivate-Lines: 1\nAAAA\nPrivate-MAC: 00\n"

func FuzzInspectData(f *testing.F) {
	key, err := Generate("fixture", nil)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(key.Private)
	f.Add(key.Private[:len(key.Private)/2])
	f.Add([]byte(malformedPPK))
	f.Add([]byte("-----BEGIN ENCRYPTED PRIVATE KEY-----\n/0==\n-----END ENCRYPTED PRIVATE KEY-----"))
	f.Fuzz(func(t *testing.T, data []byte) {
		info, err := InspectData("fixture", data)
		if err != nil && err.Error() == "" {
			t.Fatal("empty inspection error")
		}
		signer, err := Parse(data, nil)
		if err == nil && (signer == nil || info.Algorithm != signer.PublicKey().Type()) {
			t.Fatal("inconsistent key identity")
		}
		if err != nil && err.Error() == "" {
			t.Fatal("empty key error")
		}
	})
}
