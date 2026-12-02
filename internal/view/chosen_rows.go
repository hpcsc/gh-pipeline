package view

import (
	"net/url"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type chosenRows struct {
	pageAddress   string
	listedRowName string
}

func (c chosenRows) opensList() bool {
	return c.listedRowName != ""
}

func (c chosenRows) listedLiveOf(environments []pipeline.Environment) *pipeline.Deployment {
	for _, environment := range environments {
		if environment.NameWithMatrixValues() == c.listedRowName {
			return environment.Live
		}
	}
	return nil
}

func (c chosenRows) query() string {
	if !c.opensList() {
		return ""
	}
	return c.queryOf(c.listedRowName)
}

func (c chosenRows) listAddressOf(rowName string) string {
	return c.pageAddress + c.queryOf(rowName)
}

func (c chosenRows) addressWithNoList() string {
	return c.pageAddress
}

func (c chosenRows) queryOf(rowName string) string {
	return "?" + url.Values{"behind": {rowName}}.Encode()
}
