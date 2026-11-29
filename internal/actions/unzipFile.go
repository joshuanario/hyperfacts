package actions

import (
	zipPkg "archive/zip"
	bytesPkg "bytes"
	"io"
)

func UnzipFile(unzipFile *zipPkg.File) ([]byte, error) {
	rc, err := unzipFile.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	var buffer bytesPkg.Buffer
	_, err = io.Copy(&buffer, rc)
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func GetZipContentsList(bytes []byte) ([]*zipPkg.File, error) {
	bytesReader := bytesPkg.NewReader(bytes)
	zipReader, err := zipPkg.NewReader(bytesReader, bytesReader.Size())
	if err != nil {
		return nil, err
	}
	return zipReader.File, nil
}
