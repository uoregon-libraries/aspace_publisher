package alma

import (
  "strings"
  "time"
  "errors"
  "fmt"
  "log/slog"
  "github.com/tidwall/sjson"
  "encoding/xml"
  "aspace_publisher/file"
  "aspace_publisher/as"
)

type BWFunMap struct {
  BibPF ProcessBWBibFun
  HoldingPF ProcessBWHoldingFun
  ItemPF ProcessBWItemFun
  Time TimeFun
  UpdateTC as.UpdateTCFun
}

type ProcessBWBibFun func(ProcessArgs, map[string]string, []map[string]string, BWFunMap)
//following the api bib update ex, i.e. just bib tags wrapping the record, no other bib data
func ProcessBWBib(args ProcessArgs, tcmap map[string]string, tccolls []map[string]string, fs BWFunMap){
  slog.Info(fmt.Sprintf("Processing bib %+v", args))
  var bib Bib
  var rec Record
  var _url string
  if args.Create {
    rec = ConstructBWMarc(tcmap, fs.Time())
    rec = Create774s(rec, tccolls)
    _url = BuildUrl([]string{"bibs"})
    bib = ConstructBWBib(rec)

  } else {
    bibxml, err := FetchByHolding(tcmap["ils_holding"])
    if err != nil { file.WriteReport(args.Filename, []string{ err.Error() }); return }
    var bibs Bibs
    err = xml.Unmarshal(bibxml, &bibs)
    if err != nil { file.WriteReport(args.Filename, []string{ err.Error() }); return }
    if len(bibs.Bib) != 1 { file.WriteReport(args.Filename, []string{ "incorrect no. of bib candidates error" }); return }
    bib = bibs.Bib[0]
    rec = UpdateBWBibRec(bib.Rec, args, tccolls)
    bib.Rec = rec
    _url = BuildUrl([]string{"bibs", bib.Mms_id })
    args.Mms_id = bib.Mms_id
  }
  params := []string{ ApiKey() }
  var result []byte
  strbib, err := bib.Stringify()
  if err != nil { file.WriteReport(args.Filename, []string{ err.Error() }); return }
  if args.Create {
    result, err = Post(_url, params, strbib, "xml")
  } else { 
    result, err = Put(_url, params, strbib, "xml")
  }
  if err != nil { file.WriteReport(args.Filename, []string{ err.Error() }); return }
  msgs := UpdateResourceBibs(tccolls)
  if args.Mms_id == "" {
    args.Mms_id = ExtractBibID(result)
    msgs = append(msgs, "Bib created: " + args.Mms_id )
  }
  file.WriteReport(args.Filename, msgs)
  fs.HoldingPF(args, rec, tcmap, fs)
}

func ConstructBWBib(rec Record) Bib {
  bib := ConstructBib("", "<record></record>", "true")
  bib.Rec = rec
  return bib
}

func ConstructBWMarc(tc_data map[string]string, t time.Time) Record{
  date1 := t.Format("20060102150405")
  date2 := t.Format("060102")

  var rec = Record{}
  rec.Leader = "00000npcaa2200000 i 4500"
  c005 := Controlfield{ Tag:"005", Value: date1 + ".0"}
  c008 := Controlfield{ Tag:"008", Value: fmt.Sprintf("%si19001920oru                 eng d", date2) }
  rec.Controlfield = []Controlfield{c005, c008}
  d245 := Datafield{ Tag:"245", Ind1: "0", Ind2: "0" }
  s245a := Subfield{ Code:"a", Value: "Multiple archival collections in a shared box with barcode " + tc_data["barcode"]}
  d245.Subfield = []Subfield{ s245a }
  d962 := Datafield{ Tag: "962", Ind1: " ", Ind2: " " }
  s962a := Subfield{ Code: "a", Value: "BoundWithRecord" }
  s9629 := Subfield{ Code: "9", Value: "local"}
  d962.Subfield = []Subfield{ s962a, s9629 }
  rec.Datafield = []Datafield{ d245, d962 }
  return rec
}

func extractMmsids(tccolls []map[string]string)[]string{
  var mmsids []string
  for _,coll := range tccolls{
    if coll["mms_id"] != "" { mmsids = append(mmsids, coll["mms_id"]) }
  }
  return mmsids
}
// requires the tccolls with mmsid
func UpdateBWBibRec(rec Record, args ProcessArgs, tccolls []map[string]string) Record{
  rec = Add774s(rec, tccolls)
  mmsids := extractMmsids(tccolls)
  rec = Remove774s(rec, mmsids)
  return rec
}

func UpdateResourceBibs(tccolls []map[string]string)[]string{
  msgs := []string{ "Updating resource bibs with 962" }
  params := []string{ ApiKey() }

  for _,v := range tccolls{
    if v["mms_id"] == "" { continue }
    bibxml, err := FetchBib(v["mms_id"])
    bib, err := UpdateResourceBib(bibxml)
    if err != nil { msgs = append(msgs, err.Error()); continue }
    if bib.Mms_id == "" { continue }
    bib_str, err := bib.Stringify()
    if err != nil { msgs = append(msgs, err.Error()); continue }
    path := []string{"bibs", v["mms_id"]}
    _url := BuildUrl(path)
    _, err = Put(_url, params, bib_str, "xml")
    if err != nil { msgs = append(msgs, err.Error()); continue }
    msgs = append(msgs, "updated " + v["mms_id"])
  }
  return msgs
}

type TimeFun func()time.Time
func GetTime()time.Time{
  return time.Now()
}

type ProcessBWHoldingFun func(ProcessArgs, Record, map[string]string, BWFunMap)
func ProcessBWHolding(args ProcessArgs, rec Record, tcmap map[string]string, fs BWFunMap){
  slog.Info(fmt.Sprintf("Starting holding %+v", args))
  path := []string{"bibs", args.Mms_id, "holdings", args.Holding_id}
  _url := BuildUrl(path)
  params := []string{ ApiKey() }
  var holding string
  var err error
  if args.Create != true {
    holdxml, err := Get(_url, params, "application/xml")
    if err != nil { file.WriteReport(args.Filename, []string{"Unable to obtain current holding: " + err.Error()}); return }
    holding, err = UpdateBWHolding(string(holdxml), tcmap) } else {
    holding, err = ConstructBWHolding(tcmap, fs.Time()) }
  if err != nil {
    if strings.Contains(err.Error(), "skip update") {
      fs.ItemPF(args, tcmap, fs)
    } else { file.WriteReport(args.Filename, []string{"Did not construct holding: " + err.Error()}); return }
  }
  var result []byte
  if args.Create {
    result, err = Post(_url, params, holding, "xml") } else {
    result, err = Put(_url, params, holding, "xml") }
  if err != nil { file.WriteReport(args.Filename, []string{"Did not push to alma: " + err.Error()}); return }
  args.Holding_id = ExtractHoldingID(result)
  fs.ItemPF(args, tcmap, fs)
}
// update barcode if needed
func UpdateBWHolding(hold string, tcmap map[string]string)(string, error){
  holding, err := ParseXML(hold, "holding")
  if err != nil { return "", err }
  sfh := holding.FindElement("//subfield[@code='h']")
  if strings.Contains(sfh.Text(), tcmap["barcode"]) {
    return "", errors.New("skip update, no change to barcode")
  }
  sfh.SetText(fmt.Sprintf("[%s]", tcmap["barcode"]))
  // acc to the API docs, remove the holdingId
  id_ptr := holding.FindElement("//holding_id")
  parent := id_ptr.Parent()
  parent.RemoveChild(id_ptr)
  str, err := holding.WriteToString()
  return str, err
}

// leader and cf008 using holding defs
// no cf005 on new holding
func ConstructBWHolding(tcmap map[string]string, t time.Time)(string, error){
  var h = Holding{}
  h.Suppress = false
  c008 := Controlfield{ Tag:"008", Value: Hold_cf008(t) }
  h.Rec.Leader = Hold_leader("")
  h.Rec.Controlfield = []Controlfield{ c008 }
  sfb := Subfield{Code:"b", Value:"SpecColl"}
  sfc := Subfield{Code:"c", Value: "spmanus"}
  sfh := Subfield{Code:"h", Value: fmt.Sprintf("[%s]", tcmap["barcode"])}
  df852 := Datafield{Ind1:"8", Ind2:" ", Tag:"852"}
  df852.Subfield = []Subfield{sfb, sfc, sfh}
  h.Rec.Datafield = []Datafield{ df852 }
  str, err := h.Stringify()
  return str, err
}
type ProcessBWItemFun func(ProcessArgs, map[string]string, BWFunMap)
//must wrap up at the end!
func ProcessBWItem(args ProcessArgs, tcmap map[string]string, fs BWFunMap){
  slog.Info(fmt.Sprintf("Starting item...args %+v, tcmap %+v", args, tcmap))
  var itembyte []byte
  var err error
  if tcmap["ils_item"] != "" {
    path := []string{"bibs", args.Mms_id, "holdings", tcmap["ils_holding"], "items", tcmap["ils_item"]}
    _url := BuildUrl(path)
    params := []string{ ApiKey() }
    itembyte, err = Get(_url, params, "application/json")
    if err != nil { file.WriteReport(args.Filename, []string{ "Error processing item: " + err.Error()}); return }
  }

  var itemstr string
  if itembyte != nil { itemstr, err = UpdateBWItem(args.Holding_id, string(itembyte), tcmap)
  } else { itemstr, err = ConstructBWItem(args.Holding_id, tcmap) }
  if err != nil { file.WriteReport(args.Filename, []string{ "Error processing item: " + err.Error()}); return }

  path := []string{ "bibs", args.Mms_id, "holdings", args.Holding_id, "items", tcmap["ils_item"]}
  _url := BuildUrl(path)
  params := []string{ ApiKey() }
  var result []byte
  //push record to alma
  if tcmap["ils_item"] == "" {
    result, err = Post(_url, params, itemstr, "json") } else {
    result, err = Put(_url, params, itemstr, "json")
  }
  if err != nil { file.WriteReport(args.Filename, []string{ "Error processing item: " + err.Error()}); return }
  var item_id string
  var msgs []string
  if tcmap["ils_item"] == "" {
    item_id = ExtractItemID(result)
    tc_id := as.ExtractID(tcmap["uri"])
    resp, err := fs.UpdateTC(args.Repo_id, args.Holding_id, item_id, args.Session_id, tc_id)
    if err != nil { msgs = append(msgs, "error updating tc: " + err.Error())
    } else {
      msgs = append(msgs, resp)
    }
  } else {
    item_id = tcmap["ils_item"]
  }
  msgs = append(msgs, "item processed: " + item_id)
  file.WriteReport(args.Filename, msgs)
}

func ConstructBWItem(holding_id string, tc_data map[string]string)(string, error){
  var item Item
  item.Holding_data.Holding_id = holding_id
  item.Holding_data.Copy_id = "1"
  item.Item_data.Library = Value{ Val: "SpecColl"}
  item.Item_data.Location = Value{ Val: "spmanus"}
  item.Item_data.Base_status = Value{ Val: "1" }
  item.Item_data.Physical_material_type = Value{ Val: "MANUSCRIPT" }
  item.Item_data.Barcode = tc_data["barcode"] //may change, eg falls off
  item.Item_data.Description = fmt.Sprintf("%s %s", tc_data["type"], tc_data["indicator"])
  policy := ItemPolicy(tc_data["type"])
  item.Item_data.Policy = Value{ Val: policy }
  istring, err := item.Stringify()
  if err != nil { return "", err}
  return istring, nil
}

// holding id is not in docs for update, but *is* in the create, leaving it in for now
func UpdateBWItem(holding_id string, item_json string, tc_data map[string]string)(string, error){
  i2, err := sjson.Set(item_json, "item_data.description", fmt.Sprintf("%s %s", tc_data["type"], tc_data["indicator"]))
  i3, err := sjson.Set(i2, "item_data.barcode", tc_data["barcode"])
  if err != nil { return "", err }
  i4, err := sjson.Delete(i3, "item_data.modification_date")
  if err != nil { return "", err }
  i5, err := sjson.Delete(i4, "item_data.creation_date")
  if err != nil { return "", err }
  i6, err := sjson.Delete(i5, "item_data.pid")
  if err != nil { return "", err }
  policy := ItemPolicy(tc_data["type"])
  i7, err := sjson.Set(i6, "item_data.policy", Value{ Val: policy })
  return i7, err
}

//return Unarranged in BOTH cases
func ItemPolicy(tctype string)string{
  if strings.Contains(tctype, "Unarranged") { return "Unarranged" }
  if strings.Contains(tctype, "Restricted") { return "Unarranged" }
  return ""
}