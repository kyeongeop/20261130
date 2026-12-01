package policy

import (
	"bufio"
	"encoding/json"
	"os"
)

type policyFile struct {
	Tenants []TenantPolicy `json:"tenants"`
}

func Load(path string) (*Store, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var document policyFile
	if err := json.NewDecoder(bufio.NewReader(file)).Decode(&document); err != nil {
		return nil, err
	}
	return NewStore(document.Tenants)
}
