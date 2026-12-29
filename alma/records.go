package alma

import (
  "encoding/xml"
  "github.com/beevik/etree"
  "github.com/tidwall/gjson"
  "encoding/json"
  "log/slog"
  "errors"
  "regexp"
  "net/url"
  "slices"
  "strings"
  "fmt"
)

func ExtractBibID(data []byte)string{
  var b Bib
  err := xml.Unmarshal(data, &b)
  if err != nil { slog.Error(err.Error()); return "" }
  return b.Mms_id
}

// GET returns json
// POST requires XML in and out
type Bib struct {
  XMLName xml.Name 	`xml:"bib"`	
  Mms_id string 	`xml:"mms_id,omitempty"`
  SuppressPublish string	`xml:"suppress_from_publishing,omitempty"`
  SuppressExternal string	`xml:"suppress_from_external_search,omitempty"`
  Rec Record `xml:"record"`
}

type Bibs struct {
  XMLName xml.Name `xml:"bibs"`
  Bib []Bib `xml:"bib"`
}

func(b Bib)Stringify()(string, error){
  output, err := xml.Marshal(b)
  if err != nil { slog.Error(err.Error()); return "", errors.New("unable to construct bib xml") }
  return string(output), nil
}

func ParseBibID(item []byte)string{
  mms_id := gjson.GetBytes(item, "bib_data.mms_id")
  return mms_id.String()
}

func ParseItemID(item []byte)string{
  item_id := gjson.GetBytes(item, "item_data.pid")
  return item_id.String()
}

func ParseHoldingItem(item []byte)(string,string){
  item_id := gjson.GetBytes(item, "item_data.pid")
  holding_id := gjson.GetBytes(item, "holding_data.holding_id")
  return holding_id.String(), item_id.String()
}

// since this is a query, it returns <bibs>
func FetchByHolding(holding_id string)([]byte, error){
  path := []string{ "bibs" }
  _url := BuildUrl(path)
  params := []string{ ApiKey(), "holdings_id=" + holding_id }
  resp,err := Get(_url, params, "application/xml")
  return resp, err
}

func FetchByBarcode(barcode string)([]byte,error){
  path := []string{ "items" }
  _url := BuildUrl(path)
  params := []string{ ApiKey(), "item_barcode=" + barcode }
  item,err := Get(_url, params, "application/json")
  return item, err
}
func FetchByItemID(tc map[string]string)([]byte,error){
  path := []string{"bibs", tc["mmsid"], "holdings", tc["holdingid"], "items", tc["itemid"] }
  _url := BuildUrl(path)
  if !ValidUrl(_url) { return nil, errors.New("could not build url for item") }
  params := []string{ ApiKey() }
  item,err := Get(_url, params, "application/json")
  return item, err
}

func FetchBib(mms_id string)([]byte, error){
  path := []string{ "bibs", mms_id }
  _url := BuildUrl(path)
  params := []string{ ApiKey() }
  bib,err := Get(_url, params, "application/xml")
  return bib, err
}

func ValidUrl(_url string) bool{
  parsed, _ := url.Parse(_url)
  re1 := regexp.MustCompile(`/almaws/v1/bibs/[0-9]+/holdings/[0-9]+/items/[0-9]+`)
  matched1 := re1.Find([]byte(parsed.Path))
  return string(matched1) == parsed.Path
}
// pulls holding list using mms_id
// expects only one holding per bib
func GetHoldingId(mms_id string)string{
  _url := BuildUrl( []string{"bibs", mms_id, "holdings"} )
  params := []string { ApiKey() }
  body,err := Get(_url, params, "application/json")
  if err != nil { return "" }
  holding_id := gjson.GetBytes(body, "holding.0.holding_id")
  return holding_id.String()
}

// pulls holding from the create output operation
func ExtractHoldingID(data []byte)string{
  var h Holding
  err := xml.Unmarshal(data, &h)
  if err != nil {}
  return h.HoldingId
}
func(h Holding)Stringify()(string, error){
  output, err := xml.Marshal(h)
  if err != nil { slog.Error(err.Error()); return "", errors.New("unable to construct holding xml") }
  return string(output), nil
}

// GET returns json
// POST requires XML in and out
type Holding struct {
  XMLName xml.Name `xml:"holding"`
  HoldingId string `xml:"holding_id,omitempty"`
  Suppress bool `xml:"suppress_from_publishing"`
  Rec Record `xml:"record"`
}

func ExtractItemID(data []byte)string{
  var i Item
  err := json.Unmarshal(data, &i)
  if err != nil {}
  return i.Item_data.Item_pid
}

func (i Item)Stringify()(string, error){
  output, err := json.Marshal(i)
  if err != nil { slog.Error(err.Error()); return "", errors.New("unable to construct item json") }
  return string(output), nil

}

type Item struct{
  Holding_data HoldingData `json:"holding_data"`
  Item_data ItemData `json:"item_data"`
}

type BibData struct{
  Mms_id string `json:"mms_id,omitempty"`
}

type HoldingData struct{
  Holding_id string `json:"holding_id"`
  Copy_id string `json:"copy_id"`
}

type ItemData struct{
  Item_pid string `json:"pid,omitempty"`
  Barcode string `json:"barcode"`
  Policy Value `json:"policy"`
  Description string `json:"description"`
  Base_status Value `json:"base_status"`
  Library Value `json:"library"`
  Location Value `json:"location"`
  Physical_material_type Value `json:"physical_material_type"`
}

type Value struct {
  Val string `json:"value"`
}

type Record struct{
  XMLName xml.Name `xml:"record"`
  Leader string `xml:"leader"`
  Controlfield []Controlfield `xml:"controlfield"`
  Datafield []Datafield `xml:"datafield"`
}

type Controlfield struct{
  XMLName xml.Name `xml:"controlfield"`
  Tag string `xml:"tag,attr"`
  Value string `xml:",chardata"`
}

type Datafield struct{
  XMLName xml.Name `xml:"datafield"`
  Tag string `xml:"tag,attr"`
  Ind1 string `xml:"ind1,attr"`
  Ind2 string `xml:"ind2,attr"`
  Subfield []Subfield `xml:"subfield"`
  Value string `xml:",chardata"`
}

type Subfield struct{
  Code string `xml:"code,attr"`
  Value string `xml:",chardata"`
}

func (d Datafield)GetSubfieldVal(code string)string{
  for _,s := range d.Subfield{
    if s.Code == code { return s.Value }
  }
  return ""
}

func (d Datafield)Check774Id(mmsids []string)bool{
  if d.Tag != "774" { return true }
  mms_id := d.GetSubfieldVal("w")
  return slices.Contains(mmsids, mms_id)
}

func Create962()Datafield{
  sa := Subfield{ Code: "a", Value: "BoundWithRecord" }
  s9 := Subfield{ Code: "9", Value: "local" }
  return Datafield{ Ind1: " ", Ind2: " ", Tag: "962", Subfield: []Subfield{sa, s9}}
}

func Add962(rec Record)Record{
  rec.Datafield = append(rec.Datafield, Create962())
  return rec
}

func Exists962(rec Record)bool {
  for _,v := range rec.Datafield {
    if v.Tag == "962" { return true }
  }
  return false
}

func Create774(tc_coll map[string]string)Datafield{
  st := Subfield{ Code: "t", Value: fmt.Sprintf("%v %v", tc_coll["identifier"], tc_coll["display_string"]) }
  sw := Subfield{ Code: "w", Value: tc_coll["mms_id"]}
  return Datafield{ Ind1: "1", Ind2: " ", Tag: "774", Subfield: []Subfield{ st, sw } }
}
//this is for a new bwbib
// if system error stop, if not existent, continue
//requires tc_coll that has been extended to include mms_id
func Create774s(rec Record, tc_colls []map[string]string)Record{
  for _,coll := range tc_colls {
    if coll["mms_id"] == "" { continue }
    d := Create774(coll)
    rec.Datafield = append(rec.Datafield, d)
  }
  return rec
}
// this is for updating a bwbib
//requires tc_coll that has been extended to include mms_id
func Add774s(rec Record, tc_colls []map[string]string)Record{
  for _,coll := range tc_colls{
    if coll["mms_id"] == "" { continue }
    if slices.ContainsFunc(rec.Datafield, func(d Datafield)bool{
      return d.GetSubfieldVal("w") == coll["mms_id"]
    }) != true {
      df := Create774(coll)
      rec.Datafield = append(rec.Datafield, df)
    }
  }
  return rec
}
// for updating bwbib
func Remove774s(rec Record, mmsids []string)Record{
  var newdf []Datafield
  for _,df := range rec.Datafield {
    if df.Check774Id(mmsids) == true { newdf = append(newdf, df) }
  }
  rec.Datafield = newdf
  return rec
}

func SkipUpdateHolding(holding *etree.Document, tcmap map[string]string)bool{
  sfh := holding.FindElement("//subfield[@code='h']")
  if strings.Contains(sfh.Text(), tcmap["barcode"]) { return true }
  return false
}