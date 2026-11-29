package serializables

import (
	"encoding/json"
	"os"
)

type JsonFile struct {
	DocumentInfo `json:"documentInfo"`
	Facts        map[string]JsonFact `json:"facts"`
}

type DocumentInfo struct {
	DocumentType string            `json:"documentType"`
	Namespaces   map[string]string `json:"namespaces"`
	Taxonomy     []string          `json:"taxonomy"`
}

type JsonFact struct {
	Value      *string       `json:"value,omitempty"`
	Decimals   *int          `json:"decimals,omitempty"`
	Dimensions JsonDimension `json:"dimensions,omitempty"`
	Links      JsonFootnote  `json:"links,omitempty"`
}

type JsonDimension map[string]string

type JsonFootnote struct {
	Footnote map[string][]string `json:"footnote,omitempty"`
}

const JsonConcept = "concept"
const JsonEntity = "entity"
const JsonPeriod = "period"
const JsonUnit = "unit"
const JsonLanguage = "language"
const JsonFootnoteId = "noteId"
const JsonLinkKey = "_"

func DecodeJsonFile(jsonData []byte) (*JsonFile, error) {
	var decoded JsonFile
	err := json.Unmarshal(jsonData, &decoded)
	return &decoded, err
}

func ReadJsonFile(filepath string) (*JsonFile, error) {
	data, err := os.ReadFile(filepath)
	if err != nil {
		return nil, err
	}
	decoded, err := DecodeJsonFile(data)
	if err != nil {
		return nil, err
	}
	return decoded, nil
}
