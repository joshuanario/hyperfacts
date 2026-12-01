package serializables

import (
	"encoding/json"
	"os"
	"path"
)

type Underscore struct {
	Entry     string
	Documents []string
	Note      string
	Remaps    []string
}

func GetMetadata(id string) (*Underscore, error) {
	underscore := Underscore{}
	b, err := os.ReadFile(path.Join(WorkingDirectoryPath, "folders", id, "_"))
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(b, &underscore)
	return &underscore, err
}
