package view

import (
	"net/url"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

type chosenRows struct {
	pageAddress   string
	listedRowName string
	firstRowName  string
	secondRowName string
}

func chosenRowsOf(pageAddress string, query url.Values) chosenRows {
	return chosenRows{pageAddress: pageAddress, listedRowName: query.Get("behind"), firstRowName: query.Get("first"), secondRowName: query.Get("second")}
}

func (c chosenRows) opensList() bool {
	return c.listedRowName != ""
}

func (c chosenRows) listedLiveOf(environments []pipeline.Environment) *pipeline.Deployment {
	return c.liveOf(environments, c.listedRowName)
}

func (c chosenRows) comparedLivesOf(environments []pipeline.Environment) (first, second *pipeline.Deployment) {
	return c.liveOf(environments, c.firstRowName), c.liveOf(environments, c.secondRowName)
}

func (c chosenRows) liveOf(environments []pipeline.Environment, rowName string) *pipeline.Deployment {
	for _, environment := range environments {
		if environment.NameWithMatrixValues() == rowName {
			return environment.Live
		}
	}
	return nil
}

func (c chosenRows) query() string {
	values := url.Values{}
	for key, rowName := range map[string]string{"behind": c.listedRowName, "first": c.firstRowName, "second": c.secondRowName} {
		if rowName != "" {
			values.Set(key, rowName)
		}
	}
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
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
