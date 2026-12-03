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

func (c chosenRows) comparesRows() bool {
	return c.firstRowName != "" || c.secondRowName != ""
}

func (c chosenRows) namesTwoRows() bool {
	return c.firstRowName != "" && c.secondRowName != "" && c.firstRowName != c.secondRowName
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
	return c.queryWith(c.listedRowName, c.firstRowName, c.secondRowName)
}

func (c chosenRows) listAddressOf(rowName string) string {
	return c.pageAddress + c.queryWith(rowName, c.firstRowName, c.secondRowName)
}

func (c chosenRows) addressWithNoList() string {
	return c.pageAddress + c.queryWith("", c.firstRowName, c.secondRowName)
}

func (c chosenRows) addressWithNoComparison() string {
	return c.pageAddress + c.queryWith(c.listedRowName, "", "")
}

func (c chosenRows) queryWith(listedRowName, firstRowName, secondRowName string) string {
	values := url.Values{}
	for key, rowName := range map[string]string{"behind": listedRowName, "first": firstRowName, "second": secondRowName} {
		if rowName != "" {
			values.Set(key, rowName)
		}
	}
	if len(values) == 0 {
		return ""
	}
	return "?" + values.Encode()
}
