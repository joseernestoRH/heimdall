package runtime

import (
	"crypto/tls"

	"github.com/joseernestoRH/heimdall/backend/internal/agent/identity"
)

func newIdentityRequest() (csrDER, keyDER []byte, err error) {
	return identity.NewRequest()
}

func saveIdentity(dir string, certDER, keyDER []byte) error {
	return identity.Save(dir, certDER, keyDER)
}

func loadIdentity(dir string) (tls.Certificate, error) {
	return identity.Load(dir)
}
