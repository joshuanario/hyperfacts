package serializables

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"joshuanario.com/hyperfacts/pkg/attr"
)

type Folder struct {
	wLock                 sync.Mutex
	EntryFileName         string
	Dir                   string
	Remaps                []string
	Documents             []*Document
	Namespaces            map[string]string
	JsonFiles             map[string]JsonFile
	Instances             map[string]InstanceFile
	Schemas               map[string]SchemaFile
	LabelLinkbases        map[string]LabelLinkbaseFile
	PresentationLinkbases map[string]PresentationLinkbaseFile
	DefinitionLinkbases   map[string]DefinitionLinkbaseFile
	CalculationLinkbases  map[string]CalculationLinkbaseFile
	Images                map[string]string
}

func Discover(id string) (*Folder, error) {
	underscore, err := GetMetadata(id)
	if err != nil {
		return nil, err
	}
	entryFileName := underscore.Entry
	inlineDocuments := underscore.Documents
	workingDir := filepath.Join(WorkingDirectoryPath, "folders", id)
	ret := &Folder{
		EntryFileName:         entryFileName,
		Dir:                   workingDir,
		Remaps:                underscore.Remaps,
		Namespaces:            make(map[string]string),
		JsonFiles:             make(map[string]JsonFile),
		Instances:             make(map[string]InstanceFile),
		Schemas:               make(map[string]SchemaFile),
		LabelLinkbases:        make(map[string]LabelLinkbaseFile),
		PresentationLinkbases: make(map[string]PresentationLinkbaseFile),
		DefinitionLinkbases:   make(map[string]DefinitionLinkbaseFile),
		CalculationLinkbases:  make(map[string]CalculationLinkbaseFile),
		Images:                make(map[string]string),
	}
	ret.processImages(workingDir)
	instanceFile, jsonFile, err := processEntryFile(workingDir, entryFileName)
	if err != nil {
		return nil, err
	}
	if instanceFile != nil {
		ret.schemaRef(instanceFile)
		ret.wLock.Lock()
		defer ret.wLock.Unlock()
		ret.Instances[entryFileName] = *instanceFile
	}
	if jsonFile != nil {
		ret.jsonTaxonomy(jsonFile)
		ret.wLock.Lock()
		defer ret.wLock.Unlock()
		ret.JsonFiles[entryFileName] = *jsonFile
	}
	documents, err := processInlineDocuments(workingDir, inlineDocuments, ret.Images)
	if err != nil {
		return nil, err
	}
	ret.Documents = documents
	return ret, nil
}

func processInlineDocuments(workingDir string, documentNames []string, images map[string]string) ([]*Document, error) {
	ret := []*Document{}
	for _, documentName := range documentNames {
		if documentName == "" {
			continue
		}
		doc, err := processInlineDocument(workingDir, documentName, images)
		if err != nil {
			return nil, err
		}
		ret = append(ret, doc)
	}
	return ret, nil
}

func processInlineDocument(workingDir string, documentName string, images map[string]string) (*Document, error) {
	ext := filepath.Ext(documentName)
	switch ext {
	case ".xhtml", ".htm", ".html":
		htmFilePath := filepath.Join(workingDir, documentName)
		data, err := os.ReadFile(htmFilePath)
		if err != nil {
			return nil, err
		}
		doc := DecodeIxbrlFile(data)
		if doc == nil {
			return nil, fmt.Errorf("failed to decode IXBRL source document")
		}
		doc.Filename = documentName
		if len(images) > 0 {
			doc.Bytes = TransformInlineImages(data, images)
		}
		return doc, nil
	default:
		return nil, fmt.Errorf("failed to decode IXBRL source document due to incorrect file type")
	}
}

func processEntryFile(workingDir string, entryFileName string) (*InstanceFile, *JsonFile, error) {
	if entryFileName == "" {
		return nil, nil, fmt.Errorf("no entry file")
	}
	ext := filepath.Ext(entryFileName)
	switch ext {
	case ".xbrl", ".xml":
		xmlFilePath := filepath.Join(workingDir, entryFileName)
		instance, err := ReadInstanceFile(xmlFilePath)
		return instance, nil, err
	case ".json":
		jsonFilePath := filepath.Join(workingDir, entryFileName)
		jsonFile, err := ReadJsonFile(jsonFilePath)
		return nil, jsonFile, err
	default:
		return nil, nil, fmt.Errorf("failed to decode xbrl entry")
	}
}

func (folder *Folder) jsonTaxonomy(file *JsonFile) {
	if file == nil {
		return
	}
	taxonomyUrls := file.Taxonomy
	var wg sync.WaitGroup
	wg.Add(len(taxonomyUrls))
	for _, iitem := range taxonomyUrls {
		go func(item string) {
			defer wg.Done()
			if item == "" {
				return
			}
			var discoveredSchema *SchemaFile
			var err error
			if attr.IsValidUrl(item) {
				discoveredSchema, err = DiscoverGlobalSchema(item)
				if err != nil {
					return
				}
			} else {
				schemaFilePath := filepath.Join(folder.Dir, item)
				discoveredSchema, err = ReadSchemaFile(schemaFilePath)
				if err != nil {
					return
				}
			}
			targetNS := attr.FindAttr(discoveredSchema.XMLAttrs, "targetNamespace")
			if targetNS == nil || targetNS.Value == "" {
				return
			}
			folder.wLock.Lock()
			folder.Namespaces[targetNS.Value] = item
			folder.wLock.Unlock()
			var wwg sync.WaitGroup
			wwg.Add(3)
			go func() {
				defer wwg.Done()
				folder.importSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.includeSchema(discoveredSchema)
			}()
			go func(iiitem string) {
				defer wwg.Done()
				folder.linkbaseRefSchema(discoveredSchema, iiitem)
			}(item)
			wwg.Wait()
			if folder.isNotLocal(item) {
				return
			}
			folder.wLock.Lock()
			folder.Schemas[item] = *discoveredSchema
			folder.wLock.Unlock()
		}(iitem)
	}
	wg.Wait()
}

func (folder *Folder) schemaRef(file *InstanceFile) {
	if file == nil {
		return
	}
	schemaRefs := file.SchemaRef
	var wg sync.WaitGroup
	wg.Add(len(schemaRefs))
	for _, iitem := range schemaRefs {
		go func(item struct {
			XMLName  xml.Name
			XMLAttrs []xml.Attr "xml:\",any,attr\""
		}) {
			defer wg.Done()
			if item.XMLName.Space != attr.LINK {
				return
			}
			hrefAttr := attr.FindAttr(item.XMLAttrs, "href")
			if hrefAttr == nil || hrefAttr.Value == "" {
				return
			}
			if attr.IsValidUrl(hrefAttr.Value) {
				go DiscoverGlobalSchema(hrefAttr.Value)
				return
			}
			schemaFilePath := filepath.Join(folder.Dir, hrefAttr.Value)
			discoveredSchema, err := ReadSchemaFile(schemaFilePath)
			if err != nil {
				return
			}
			targetNS := attr.FindAttr(discoveredSchema.XMLAttrs, "targetNamespace")
			if targetNS == nil || targetNS.Value == "" {
				return
			}
			folder.wLock.Lock()
			folder.Namespaces[targetNS.Value] = hrefAttr.Value
			folder.wLock.Unlock()
			var wwg sync.WaitGroup
			wwg.Add(3)
			go func() {
				defer wwg.Done()
				folder.importSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.includeSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.linkbaseRefSchema(discoveredSchema, "")
			}()
			wwg.Wait()
			if folder.isNotLocal(hrefAttr.Value) {
				return
			}
			folder.wLock.Lock()
			folder.Schemas[hrefAttr.Value] = *discoveredSchema
			folder.wLock.Unlock()
		}(iitem)
	}
	wg.Wait()
}

func (folder *Folder) includeSchema(file *SchemaFile) {
	if file == nil {
		return
	}
	includes := file.Include
	var wg sync.WaitGroup
	wg.Add(len(includes))
	for _, iitem := range includes {
		go func(item struct {
			XMLName  xml.Name
			XMLAttrs []xml.Attr "xml:\",any,attr\""
		}) {
			defer wg.Done()
			if item.XMLName.Space != attr.XSD {
				return
			}
			schemaLocationAttr := attr.FindAttr(item.XMLAttrs, "schemaLocation")
			if schemaLocationAttr == nil || schemaLocationAttr.Value == "" {
				return
			}
			var discoveredSchema *SchemaFile
			var err error
			baseUrl := ""
			if attr.IsValidUrl(schemaLocationAttr.Value) {
				baseUrl = schemaLocationAttr.Value
				discoveredSchema, err = DiscoverGlobalSchema(schemaLocationAttr.Value)
				if err != nil {
					return
				}
			} else {
				schemaFilePath := filepath.Join(folder.Dir, schemaLocationAttr.Value)
				discoveredSchema, err = ReadSchemaFile(schemaFilePath)
				if err != nil {
					return
				}
			}
			targetNS := attr.FindAttr(discoveredSchema.XMLAttrs, "targetNamespace")
			if targetNS == nil || targetNS.Value == "" {
				return
			}
			folder.wLock.Lock()
			folder.Namespaces[targetNS.Value] = schemaLocationAttr.Value
			folder.wLock.Unlock()
			var wwg sync.WaitGroup
			wwg.Add(3)
			go func() {
				defer wwg.Done()
				folder.importSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.includeSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.linkbaseRefSchema(discoveredSchema, baseUrl)
			}()
			wwg.Wait()
			if folder.isNotLocal(schemaLocationAttr.Value) {
				return
			}
			folder.wLock.Lock()
			folder.Schemas[schemaLocationAttr.Value] = *discoveredSchema
			folder.wLock.Unlock()
		}(iitem)
	}
	wg.Wait()
}

func (folder *Folder) isNotLocal(location string) bool {
	isUrl := attr.IsValidUrl(location)
	if len(folder.Remaps) > 0 {
		return isUrl && !slices.ContainsFunc(folder.Remaps, func(prefix string) bool {
			return prefix != "" && strings.HasPrefix(location, prefix)
		})
	}
	return isUrl
}

func (folder *Folder) importSchema(file *SchemaFile) {
	if file == nil {
		return
	}
	imports := file.Import
	var wg sync.WaitGroup
	wg.Add(len(imports))
	for _, iitem := range imports {
		go func(item struct {
			XMLName  xml.Name
			XMLAttrs []xml.Attr "xml:\",any,attr\""
		}) {
			defer wg.Done()
			if item.XMLName.Space != attr.XSD {
				return
			}
			namespaceAttr := attr.FindAttr(item.XMLAttrs, "namespace")
			if namespaceAttr == nil || namespaceAttr.Value == "" {
				return
			}
			schemaLocationAttr := attr.FindAttr(item.XMLAttrs, "schemaLocation")
			if schemaLocationAttr == nil || schemaLocationAttr.Value == "" {
				return
			}
			folder.wLock.Lock()
			folder.Namespaces[namespaceAttr.Value] = schemaLocationAttr.Value
			folder.wLock.Unlock()
			var discoveredSchema *SchemaFile
			var err error
			if attr.IsValidUrl(schemaLocationAttr.Value) {
				discoveredSchema, err = DiscoverGlobalSchema(schemaLocationAttr.Value)
				if err != nil {
					return
				}
			} else {
				schemaFilePath := filepath.Join(folder.Dir, schemaLocationAttr.Value)
				discoveredSchema, err = ReadSchemaFile(schemaFilePath)
				if err != nil {
					return
				}
			}
			var wwg sync.WaitGroup
			wwg.Add(3)
			go func() {
				defer wwg.Done()
				folder.importSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.includeSchema(discoveredSchema)
			}()
			go func() {
				defer wwg.Done()
				folder.linkbaseRefSchema(discoveredSchema, "")
			}()
			wwg.Wait()
			if folder.isNotLocal(schemaLocationAttr.Value) {
				return
			}
			folder.wLock.Lock()
			folder.Schemas[schemaLocationAttr.Value] = *discoveredSchema
			folder.wLock.Unlock()
		}(iitem)
	}
	wg.Wait()
}

func (folder *Folder) linkbaseRefSchema(file *SchemaFile, baseUrl string) {
	if file == nil {
		return
	}
	var wg sync.WaitGroup
	for _, annotation := range file.Annotation {
		if annotation.XMLName.Space != attr.XSD {
			continue
		}
		for _, appinfo := range annotation.Appinfo {
			if appinfo.XMLName.Space != attr.XSD {
				continue
			}
			for _, iitem := range appinfo.LinkbaseRef {
				wg.Add(1)
				go func(item struct {
					XMLName  xml.Name
					XMLAttrs []xml.Attr "xml:\",any,attr\""
				}) {
					defer wg.Done()
					if item.XMLName.Space != attr.LINK {
						return
					}
					arcroleAttr := attr.FindAttr(item.XMLAttrs, "arcrole")
					if arcroleAttr == nil || arcroleAttr.Name.Space != attr.XLINK || arcroleAttr.Value != attr.LINKARCROLE {
						return
					}
					typeAttr := attr.FindAttr(item.XMLAttrs, "type")
					if typeAttr == nil || typeAttr.Name.Space != attr.XLINK || typeAttr.Value != "simple" {
						return
					}
					roleAttr := attr.FindAttr(item.XMLAttrs, "role")
					if roleAttr == nil || roleAttr.Name.Space != attr.XLINK || roleAttr.Value == "" {
						return
					}
					hrefAttr := attr.FindAttr(item.XMLAttrs, "href")
					if hrefAttr == nil || hrefAttr.Name.Space != attr.XLINK || hrefAttr.Value == "" {
						return
					}
					linkbaseFilePath := filepath.Join(folder.Dir, hrefAttr.Value)
					linkbaseFilePathKey := hrefAttr.Value
					if baseUrl != "" {
						base, err := url.Parse(baseUrl)
						if err != nil {
							return
						}
						ref, err := url.Parse(hrefAttr.Value)
						if err != nil {
							return
						}
						linkbaseFilePath = base.ResolveReference(ref).String()
						linkbaseFilePathKey = linkbaseFilePath
					}
					var err error
					var data []byte
					switch roleAttr.Value {
					case attr.PresentationLinkbaseRef:
						var discoveredPre *PresentationLinkbaseFile
						if attr.IsValidUrl(linkbaseFilePath) {
							data, err = DiscoverGlobalFile(linkbaseFilePath)
							if err != nil {
								return
							}
							discoveredPre, err = DecodePresentationLinkbaseFile(data)
							if err != nil {
								return
							}
						} else {
							discoveredPre, err = ReadPresentationLinkbaseFile(linkbaseFilePath)
							if err != nil {
								return
							}
						}
						if folder.isNotLocal(linkbaseFilePathKey) {
							return
						}
						folder.wLock.Lock()
						folder.PresentationLinkbases[linkbaseFilePathKey] = *discoveredPre
						folder.wLock.Unlock()
					case attr.DefinitionLinkbaseRef:
						var discoveredDef *DefinitionLinkbaseFile
						if attr.IsValidUrl(linkbaseFilePath) {
							data, err = DiscoverGlobalFile(linkbaseFilePath)
							if err != nil {
								return
							}
							discoveredDef, err = DecodeDefinitionLinkbaseFile(data)
							if err != nil {
								return
							}
						} else {
							discoveredDef, err = ReadDefinitionLinkbaseFile(linkbaseFilePath)
							if err != nil {
								return
							}
						}
						if folder.isNotLocal(linkbaseFilePathKey) {
							return
						}
						folder.wLock.Lock()
						folder.DefinitionLinkbases[linkbaseFilePathKey] = *discoveredDef
						folder.wLock.Unlock()
					case attr.CalculationLinkbaseRef:
						var discoveredCal *CalculationLinkbaseFile
						if attr.IsValidUrl(linkbaseFilePath) {
							data, err = DiscoverGlobalFile(linkbaseFilePath)
							if err != nil {
								return
							}
							discoveredCal, err = DecodeCalculationLinkbaseFile(data)
							if err != nil {
								return
							}
						} else {
							discoveredCal, err = ReadCalculationLinkbaseFile(linkbaseFilePath)
							if err != nil {
								return
							}
						}
						if folder.isNotLocal(linkbaseFilePathKey) {
							return
						}
						folder.wLock.Lock()
						folder.CalculationLinkbases[linkbaseFilePathKey] = *discoveredCal
						folder.wLock.Unlock()
					case attr.LabelLinkbaseRef:
						var discoveredLab *LabelLinkbaseFile
						if attr.IsValidUrl(linkbaseFilePath) {
							data, err = DiscoverGlobalFile(linkbaseFilePath)
							if err != nil {
								return
							}
							discoveredLab, err = DecodeLabelLinkbaseFile(data)
							if err != nil {
								return
							}
						} else {
							discoveredLab, err = ReadLabelLinkbaseFile(linkbaseFilePath)
							if err != nil {
								return
							}
						}
						if folder.isNotLocal(linkbaseFilePathKey) {
							return
						}
						folder.wLock.Lock()
						folder.LabelLinkbases[linkbaseFilePathKey] = *discoveredLab
						folder.wLock.Unlock()
					default:
						break
					}
				}(iitem)
			}
		}
	}
	wg.Wait()
}

func (folder *Folder) processImages(workingDir string) {
	files, err := os.ReadDir(workingDir)
	if err != nil {
		return
	}

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		bytes, err := os.ReadFile(path.Join(workingDir, file.Name()))
		if err != nil {
			continue
		}

		base64Encoding := ""
		mimeType := http.DetectContentType(bytes)

		switch mimeType {
		case "image/jpeg":
			base64Encoding += "data:image/jpeg;base64,"
		case "image/png":
			base64Encoding += "data:image/png;base64,"
		default:
			continue
		}
		base64Encoding += base64.StdEncoding.EncodeToString(bytes)
		folder.Images[file.Name()] = base64Encoding
	}
}
