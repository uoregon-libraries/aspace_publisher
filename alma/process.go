package alma

import(
  "strings"
  "os"
  "log"
  "net/url"
  "net/http"
  "time"
  "slices"
  "errors"
  "fmt"
  "aspace_publisher/file"
  "aspace_publisher/as"
  "aspace_publisher/oclc"
  "github.com/tidwall/gjson"
  "log/slog"
)

type ProcessArgs struct {
  Repo_id string
  Resource_id string
  Mms_id string
  Holding_id string
  Session_id string
  Oclc_token string
  Oclc_id string
  Create bool
  Id_0 string
  Filename string
  Boundwith bool
}

func (p ProcessArgs)Mapify()map[string]string{
  pa_map := map[string]string{}
  pa_map["repo_id"] = p.Repo_id
  pa_map["resource_id"] = p.Resource_id
  pa_map["mms_id"] = p.Mms_id
  pa_map["holding_id"] = p.Holding_id
  pa_map["session_id"] = p.Session_id
  pa_map["oclc_token"] = p.Oclc_token
  pa_map["oclc_id"] = p.Oclc_id
  pa_map["id_0"] = p.Id_0
  pa_map["filename"] = p.Filename
  return pa_map
}

type FunMap struct {
  BoundwithPF ProcessBoundwithFun
  HoldingAPF ProcessHoldingAFun
  HoldingBPF ProcessHoldingBFun
  ItemsPF ProcessItemsFun
  ItemPF ProcessItemFun
  CallWorker CallWorkerFun
  AfterBib as.AfterBibFun
  UpdateTC as.UpdateTCFun
  SetHolding oclc.SetHoldingFun
  CheckForMissingPF CheckItemsForMissingFun
  Time TimeFun
}

// updates are handled magically via oclc, EXCEPT 962
func ProcessBib(args ProcessArgs, marc_string string, rjson []byte, tcmap []map[string]string, fs FunMap){
  slog.Info(fmt.Sprintf("Creating bib %+v", args))
  var bib Bib
  var err error
  var msgs []string
  // assemble record
  if args.Create {
    bib = ConstructBib(args.Mms_id, marc_string, "false")
  } else if args.Boundwith {
    bibxml, err := FetchBib(args.Mms_id)
    if err != nil { file.WriteReport(args.Filename, []string{ "Unable to fetch bib: " + err.Error() }); return }
    bib, err = UpdateResourceBib(bibxml)
    if err != nil {
      file.WriteReport(args.Filename, []string{ "Unable to construct bib: " + err.Error() }); return
    } else if bib.Mms_id == "" {
      file.WriteReport(args.Filename, []string{ "no update to bib" })
      fs.BoundwithPF(args, marc_string, tcmap, fs)
      return
    }
  }

  bib_str, err := bib.Stringify()
  if err != nil { file.WriteReport(args.Filename, []string{ "Unable to construct bib: " + err.Error() }); return }
  path := []string{"bibs", args.Mms_id}
  _url := BuildUrl(path)
  params := []string{ ApiKey() }

  // push to alma
  if args.Create {
    result, err := Post(_url, params, bib_str, "xml")
    if err != nil { file.WriteReport(args.Filename, []string{"Unable to publish bib" + err.Error()}); return }
    args.Mms_id = ExtractBibID(result)
    msgs = append(msgs, "created " + args.Mms_id)
    //update the aspace resource
    err = fs.AfterBib(rjson, args.Mapify())
    if err != nil { msgs = append(msgs, err.Error()) }
    //link to network zone handled by separate worker
    fs.CallWorker("startLTNJob", map[string]string{ "id": args.Mms_id, "filename": args.Filename })
    res,_,err := fs.SetHolding(args.Oclc_id, args.Oclc_token)
    if err != nil {
      msgs = append(msgs, err.Error())
    } else {
      msgs = append(msgs, res)
    }
  } else if args.Boundwith{
    _, err = Put(_url, params, bib_str, "xml")
    if err != nil {
       file.WriteReport(args.Filename, []string{"Unable to publish bib" + err.Error()}); return
    } else {
      msgs = append(msgs,  "updated " + args.Mms_id)
    }
  }
  file.WriteReport(args.Filename, msgs)
  fs.BoundwithPF(args, marc_string, tcmap, fs)
}

func BuildUrl(path []string)string{
  _url,_ := url.Parse(os.Getenv("ALMA_URL"))
  path = slices.DeleteFunc(path, func(str string) bool {
    return str == ""
  })
  string_path := strings.Join(path, "/")
  _url = _url.JoinPath(string_path)
  return _url.String()
}

// only handles updates
type ProcessBoundwithFun func(ProcessArgs, string, []map[string]string, FunMap)
// if not boundwith, set the args.Holding_id to tc["ils_holding"]
// will only call ProcessHolding if finds non-boundwith tc
// if boundwith true and error occurs, write report and stop once loop is complete
// use of args.Holding_id assumes there is only one holding per bib
func ProcessBoundwith(args ProcessArgs,marc_string string, tcmap []map[string]string, fs FunMap){
  var process_holding = false
  slog.Info(fmt.Sprintf("Looking for boundwith to process %+v", args))
  msgs := []string{}
  for _,tc := range tcmap{
    if tc["boundwith"] == "true" {
      path := []string{"bibs", tc["mms_id"] }
      _url := BuildUrl(path)
      params := []string{ ApiKey() }
      bwbib_byte, err := Get(_url, params, "application/xml")
      if err != nil { msgs = append(msgs, err.Error()); continue }
      bwbib, err := UpdateBoundwith(bwbib_byte, marc_string, args.Mms_id, args.Id_0, tc)
      if err != nil { msgs = append(msgs, err.Error()); continue }
      bwbib_str, err := bwbib.Stringify()
      if err != nil { msgs = append(msgs, err.Error()); continue }
      _, err = Put(_url, params, bwbib_str, "xml")
      if err != nil { msgs = append(msgs, err.Error()); continue }
    } else {
      if args.Holding_id == "" { args.Holding_id = tc["ils_holding"] }
      process_holding = true
    }
  }
  //check for potential alma items that no longer exist in aspace
  //do this here bc we need the holding id which has just been set
  //currently takes no action
  if !args.Create { fs.CheckForMissingPF(args, tcmap) }

  if !process_holding { msgs = append(msgs, "no items to update") }
  if len(msgs) != 0 { file.WriteReport(args.Filename, msgs) }
  if process_holding {
    if args.Holding_id == "" {
      fs.HoldingAPF(args, marc_string, tcmap, fs)
    } else {
      fs.HoldingBPF(args, marc_string, tcmap, fs)
    }
  }
}

type ProcessHoldingAFun func(ProcessArgs, string, []map[string]string, FunMap)
// does not use tcmap, passes it to items processing which does
// "A" method handles creates
func ProcessHoldingA(args ProcessArgs, marc_string string, tcmap []map[string]string, fs FunMap){
  slog.Info(fmt.Sprintf("Creating holding %+v", args))
  path := []string{"bibs", args.Mms_id, "holdings", args.Holding_id}
  _url := BuildUrl(path)
  params := []string{ ApiKey() }
  var result []byte
  holding, err := ConstructHolding(marc_string, args.Id_0, fs.Time())
  if err != nil { file.WriteReport(args.Filename, []string{"Unable to construct holding: " + err.Error()}); return }
  holdingstr, err := holding.Stringify()
  if err != nil { file.WriteReport(args.Filename, []string{"Unable to construct holding: " + err.Error()}); return }
  result, err = Post(_url, params, holdingstr, "xml")
  if err != nil { file.WriteReport(args.Filename, []string{"Unable to push to alma: " + err.Error()}); return }
  args.Holding_id = ExtractHoldingID(result)
  fs.ItemsPF(args, tcmap, fs)
}

type ProcessHoldingBFun func(ProcessArgs, string, []map[string]string, FunMap)
// "B" method handles updates
func ProcessHoldingB(args ProcessArgs, marc_string string, tcmap []map[string]string, fs FunMap){
  slog.Info(fmt.Sprintf("Updating holding %+v", args))
  path := []string{"bibs", args.Mms_id, "holdings", args.Holding_id}
  _url := BuildUrl(path)
  params := []string{ ApiKey() }
  holdxml, err := Get(_url, params, "application/xml")
  if err != nil { file.WriteReport(args.Filename, []string{"Unable to obstain current holding: " + err.Error()}); return }
  holdingstr, err := UpdateHolding(marc_string, string(holdxml))
  if err != nil {
    if err.Error() == "skip update" {
      fs.ItemsPF(args, tcmap, fs)
      return
    } else {
      file.WriteReport(args.Filename, []string{"Unable to construct holding: " + err.Error()}); return
    }
  }
  _, err = Put(_url, params, holdingstr, "xml")
  if err != nil { file.WriteReport(args.Filename, []string{"Unable to push to alma: " + err.Error()}); return }
  fs.ItemsPF(args, tcmap, fs)
}

type ProcessItemsFun func(ProcessArgs, []map[string]string, FunMap)
func ProcessItems(args ProcessArgs, tcmap []map[string]string, fs FunMap){
  itemlist := []string{} //for reporting
  msgs := []string{} //also for reporting
  slog.Info(fmt.Sprintf("Processing items %+v", args))
  // iterate through the top containers
  // if an error occurs during the loop, report and continue
  for _,tc := range tcmap{
    var itembyte []byte
    var err error
    if tc["boundwith"] == "true" { continue } // skip boundwith containers
    if tc["ils_item"] != "" { //this is an update
      path := []string{"bibs", args.Mms_id, "holdings", tc["ils_holding"], "items", tc["ils_item"]}
      _url := BuildUrl(path)
      params := []string{ ApiKey() }
      itembyte, err = Get(_url, params, "application/json")
      if err != nil { msgs = append(msgs, "Unable to request Alma item: " + err.Error()); continue }
    }
    item_id, err := fs.ItemPF(args, string(itembyte), tc)
    if err != nil { msgs = append(msgs, "Unable to process Alma item: " + err.Error()); continue }
    itemlist = append(itemlist, item_id)
    if tc["ils_item"] == "" {
      tc_id := as.ExtractID(tc["uri"])
      result, err := fs.UpdateTC(args.Repo_id, args.Holding_id, item_id, args.Session_id, tc_id)
      if err != nil { msgs = append(msgs, "Unable to update TC in aspace: " + err.Error()); continue
      } else {
        msgs = append(msgs, result)
      }
    }
  }
  msgs = append(msgs, "items processed: " + strings.Join(itemlist, ", "))
  file.WriteReport(args.Filename, msgs)
}

type ProcessItemFun func(ProcessArgs, string, map[string]string)(string, error)
// does not log or write reports
func ProcessItem(args ProcessArgs, itemjson string, tcmap map[string]string)(string, error){
  slog.Info(fmt.Sprintf("Starting item...args %+v, tcmap %+v", args, tcmap))
  //assemble item record
  itemstr := ""
  var err error
  if itemjson != "" { itemstr, err = UpdateItem(args.Holding_id, itemjson, tcmap)
  } else { itemstr, err = ConstructItem(args.Holding_id, itemjson, tcmap) }
  if err != nil { return "", errors.New("Unable to construct item" + err.Error()) }

  path := []string{ "bibs", args.Mms_id, "holdings", args.Holding_id, "items", tcmap["ils_item"]}
  _url := BuildUrl(path)
  params := []string{ ApiKey() }
  var result []byte
  //push record to alma
  if tcmap["ils_item"] == "" {
    result, err = Post(_url, params, itemstr, "json") } else {
    result, err = Put(_url, params, itemstr, "json")
  }
  if err != nil { return "", errors.New("problem posting to alma: " + err.Error()) }
  var item_id string
  if tcmap["ils_item"] == "" {
    item_id = ExtractItemID(result) } else {
    item_id = tcmap["ils_item"]
  }
  return item_id, err
}
// to be run at the start of the alma workflow.
// necessary to acquire boundwith bib ids
// currently assumes that if boundwith is true, bwbib exists
// if barcode on boundwith has changed, failed lookup is a fatal error here
// barcode must be fixed using the boundwith endpoint

func CheckTCMap(tcmap []map[string]string)([]map[string]string, error){
  for _,tc := range tcmap{
    if tc["barcode"] == "" {
      return tcmap, errors.New(fmt.Sprintf("error: item does not have barcode"))
    }
    if tc["boundwith"] != "true" { // skip unless bw
      continue
    }
    item, err := FetchByBarcode(tc["barcode"])
    if err != nil { return tcmap, err }
    tc["mms_id"] = ParseBibID(item)
  }
  return tcmap, nil
}

func ApiKey()string{
  key := os.Getenv("ALMA_KEY")
  return "apikey=" + key
}

type LinkToNetworkFun func([]string, string)
func LinkToNetwork(list []string, filename string){
  slog.Info(fmt.Sprintf("Starting LTN...mmsid %s, fname %s", list[0], filename))
  setid := os.Getenv("LINK_TO_NETWORK_SET")
  jobid := os.Getenv("LINK_TO_NETWORK_JOB")
  err := UpdateSet("LINK_TO_NETWORK_SET", "BIB_MMS", list)
  if err != nil { file.WriteReport(filename, []string{ "problem updating alma set: " + err.Error()}); return }
  var params = []Param{
    Param{ Name: Val{ Value: "set_id" }, Value: setid },
    Param{ Name: Val{ Value: "contribute_nz" }, Value: "true" },
    Param{ Name: Val{ Value: "non_serial_match_profile" }, Value: "com.exlibris.repository.mms.match.uniqueOCLC" },
    Param{ Name: Val{ Value: "non_serial_match_prefix" }, Value: "" },
    Param{ Name: Val{ Value: "serial_match_profile" }, Value: "com.exlibris.repository.mms.match.uniqueOCLC" },
    Param{ Name: Val{ Value: "serial_match_prefix" }, Value: "" },
    Param{ Name: Val{ Value: "ignoreResourceType" }, Value: "false" },
  }
  instance,err := SubmitJob(jobid, params)
  if err != nil { file.WriteReport(filename, []string{ "problem submitting alma job: " + err.Error() } ); return }
  slog.Info("preparing to run check job")
  span,_ := time.ParseDuration(os.Getenv("JOB_WAIT_TIME"))
  time.Sleep(span)
  CheckJob(instance, nil, filename, nil)
}

type CallWorkerFun func(string, map[string]string) error
// worker_path eg startLTNJob
// args must be passed as a query
func CallWorker(worker_path string, args map[string]string) error{
  _url,err := BuildWorkerUrl(worker_path, args)
  if err != nil { return err }
  _, err = http.Get(_url)
  if err != nil { log.Println(err); return err }
  return nil
}

func BuildWorkerUrl(worker_path string, args map[string]string)(string, error){
  _url, err := url.Parse(os.Getenv("WORKER_URL"))
  if err != nil { log.Println(err); return "", err}
  _url = _url.JoinPath(worker_path)
  query := _url.Query()
  for k,v := range args{
    query.Set(k, v)
  }
  params := query.Encode()
  // url.QueryEscape(params) not needed
  _url.RawQuery = params
  return _url.String(), nil
}

func BaseUrl()string{
  return os.Getenv("ALMA_URL")
}

func CompileMissing(itemlist []byte, tc_items []string) []ShortItem{
  items := gjson.GetBytes(itemlist, "item")
  result := []ShortItem{}
  for _, item :=  range items.Array(){
    p := ParseShortItem(item.String())
    if InRange(p.Pid, tc_items) == false { result = append(result, p) }
  }
  return result
}

func InRange(str string, arr []string) bool{
  for _, val := range arr {
    if str == val { return true }
  }
  return false
}

func BuildMessageFromMissing(missing []ShortItem) []string{
  messagelist := []string{}
  for _, item := range missing {
    messagelist = append(messagelist, item.Stringify())
  }
  return messagelist
}

func (s ShortItem) Stringify() string{
  return fmt.Sprintf("%s,%s,%s,%s,%s", s.Pid, s.Barcode, s.CallNumber, s.Title, s.Description)
}

func ParseShortItem(item string) ShortItem{
  p := gjson.Get(item, "item_data.pid").String()
  b := gjson.Get(item, "item_data.barcode").String()
  d := gjson.Get(item, "item_data.description").String()
  c := gjson.Get(item, "holding_data.call_number").String()
  t := gjson.Get(item, "bib_data.title").String()
  return ShortItem{ Pid: p, Barcode: b, Description: d, CallNumber: c, Title: t }
}

type ShortItem struct{
  Pid string
  Barcode string
  Description string
  CallNumber string
  Title string
}

// exclude  boundwith items
func PullItemIds(tcmap []map[string]string) []string{
  pids := []string{}
  for _,item := range tcmap{
    if item["boundwith"] == "true" { continue }
    pids = append(pids, item["ils_item"])
  }
  return pids
}

type CheckItemsForMissingFun func(ProcessArgs, []map[string]string)
//Note: the request used here assumes there is only one holding per bib.
func CheckItemsForMissing(args ProcessArgs, tcmap []map[string]string){
  tc_items := PullItemIds(tcmap)
  if args.Holding_id == "" { file.WriteReport(args.Filename, []string{"Skipping barcode comparison, no holding available for lookup."}); return }
  path := []string{"bibs", args.Mms_id, "holdings", "ALL", "items"}
  _url := BuildUrl(path)
  params := []string{ ApiKey(), "view=brief" }
  itemsjson, err := Get(_url, params, "application/json")
  if err != nil { file.WriteReport(args.Filename, []string{"Unable to request Alma items: " + err.Error()}); return }
  missing := CompileMissing(itemsjson, tc_items)
  if len(missing) != 0 {
    export_name := fmt.Sprintf("Resource%s_ItemsForDelete.csv", args.Resource_id)
    messages := []string{ "Pid,Barcode,CallNumber,Title,Description" }
    messages = append(messages, BuildMessageFromMissing(missing)...)
    file.WriteReport(export_name, messages)
    base_url := os.Getenv("HOME_URL")
    file.WriteReport(args.Filename, []string{fmt.Sprintf("see items for removal at <a href=\"%s/reports/%s\">%s</a></p>", base_url, export_name, export_name)})
  }
}
