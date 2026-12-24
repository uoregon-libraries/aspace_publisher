package main

import (
	"encoding/xml"
	"errors"
	"slices"
	"strings"
)

type marcRecord struct {
	XMLName  xml.Name      `xml:"record"`
	Leader   string        `xml:"leader"`
	Controls []marcControl `xml:"controlfield"`
	Fields   []marcField   `xml:"datafield"`
}

type marcControl struct {
	Tag   string `xml:"tag,attr"`
	Value string `xml:",chardata"`
}

type marcField struct {
	Tag       string         `xml:"tag,attr"`
	Ind1      string         `xml:"ind1,attr"`
	Ind2      string         `xml:"ind2,attr"`
	Subfields []marcSubfield `xml:"subfield"`
}

type marcSubfield struct {
	Code  string `xml:"code,attr"`
	Value string `xml:",chardata"`
}

func parseMARC(data []byte) (marcRecord, error) {
	var rec marcRecord
	if err := xml.Unmarshal(data, &rec); err != nil {
		return rec, err
	}
	if rec.Leader == "" {
		return rec, errors.New("no leader")
	}
	return rec, nil
}

// get returns the first matching subfield, or a blank string
func (rec *marcRecord) get(tag, code string) string {
	for _, f := range rec.Fields {
		if f.Tag != tag {
			continue
		}
		for _, sub := range f.Subfields {
			if sub.Code == code {
				return strings.TrimSpace(sub.Value)
			}
		}
	}
	return ""
}

// setControl replaces a control field, or adds it in order
func (rec *marcRecord) setControl(tag, value string) {
	rec.Controls = slices.DeleteFunc(rec.Controls, func(c marcControl) bool { return c.Tag == tag })
	i := slices.IndexFunc(rec.Controls, func(c marcControl) bool { return c.Tag > tag })
	if i < 0 {
		i = len(rec.Controls)
	}
	rec.Controls = slices.Insert(rec.Controls, i, marcControl{Tag: tag, Value: value})
}

// setOCLC035 replaces the 035 that has the OCLC number, or adds it in order
func (rec *marcRecord) setOCLC035(num string) {
	rec.Fields = slices.DeleteFunc(rec.Fields, func(f marcField) bool {
		return f.Tag == "035" && slices.ContainsFunc(f.Subfields, func(sub marcSubfield) bool {
			return strings.HasPrefix(sub.Value, "(OCoLC)")
		})
	})
	i := slices.IndexFunc(rec.Fields, func(f marcField) bool { return f.Tag > "035" })
	if i < 0 {
		i = len(rec.Fields)
	}
	rec.Fields = slices.Insert(rec.Fields, i, marcField{
		Tag: "035", Ind1: " ", Ind2: " ",
		Subfields: []marcSubfield{{Code: "a", Value: "(OCoLC)" + num}},
	})
}
