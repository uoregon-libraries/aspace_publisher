package as

import (
  "github.com/tidwall/gjson"
  "github.com/tidwall/sjson"
  "slices"
  "encoding/json"
  "log/slog"
  "strconv"
  "regexp"
  "fmt"
  "errors"
  "net/url"
)

type TopContainer struct{
  Uri string `json:"uri"`
  Barcode string `json:"barcode"`
  Indicator string `json:"indicator"`
  Type string `json:"type"`
  Ils_holding string `json:"ils_holding_id"`
  Ils_item string `json:"ils_item_id"`
  Boundwith bool
  UpdateRefs bool
  Collection []Collection `json:"collection"`
}

type Collection struct{
  Ref string `json:"ref"`
  Identifier string `json:"identifier"`
  Display string `json:"display_string"`
}

// helper to avoid including the as package in alma construct
func (t TopContainer)Mapify()map[string]string{
  tc_map := map[string]string{}
  tc_map["type"] = t.Type
  tc_map["indicator"] = t.Indicator
  tc_map["barcode"] = t.Barcode
  tc_map["boundwith"] = strconv.FormatBool(t.Boundwith)
  tc_map["uri"] = t.Uri
  tc_map["ils_holding"] = t.Ils_holding
  tc_map["ils_item"] = t.Ils_item
  tc_map["update_refs"] = strconv.FormatBool(t.UpdateRefs)
  return tc_map
}

//want [{"ref":"",identifier:"","display_string":""}]
func (t TopContainer)Colls()[]map[string]string{
  var tc_colls []map[string]string
  for _,v := range t.Collection {
    tc_colls = append(tc_colls, map[string]string{ "ref": v.Ref, "identifier": v.Identifier, "display_string": v.Display })
  }
  return tc_colls
}

func (t TopContainer)StringifyColls()string{
  colls := t.Colls()
  strcolls := colls[0]["display_string"]
  for i:= 1; i < len(colls); i++ {
    strcolls += fmt.Sprintf(", %s", colls[i]["display_string"])
  }
  return strcolls
}

// possible errs include validation err
// does not check for empty mmsid!
func (t TopContainer)CollsWithMmsids(repo_id, session string)([]map[string]string, error){
  colls := t.Colls()
  for _,coll := range colls{
    id := ExtractID(coll["ref"])
    mmsid, _, err := GetMmsId(repo_id, id, session)
    if err != nil { return colls, err }
    coll["mms_id"] = mmsid
  }
  return colls, nil
}

// should return an error if it's a system error
// but not if it's a non-exist
func (t TopContainer)GetMmsIds(repo_id, session string)([]string, error){
  var mmsids []string
  for _,coll := range t.Colls(){
    id := ExtractID(coll["ref"])
    mmsid, empty, err := GetMmsId(repo_id, id, session)
    if err != nil { return mmsids, err }
    if empty == true { continue }
    mmsids = append(mmsids, mmsid)
  }
  return mmsids, nil
}

//returns array of top container ids (paths)
//json_list example: [{"ref":"/repositories/2/top_containers/59527"}]
func TCListPublished(session_id, repo_id, id string)([]string, error){
  json_list, err := AcquireJson(session_id, repo_id, "resources/" + id + "/top_containers")
  if err != nil { return nil, err }
  pathlist := gjson.GetBytes(json_list, "#.ref")
  idlist := []string{}
  for _, tc_id := range pathlist.Array() {
    if slices.Contains(idlist, tc_id.String()) == false {
      idlist = append(idlist, tc_id.String())
    }
  }
  return idlist, nil
}

func TCList(session_id, repo_id, resource_id string)([]string, error){
  var list []string
  response, err := AcquireJson(session_id, repo_id, search_string(repo_id, resource_id, "1"))
  if err != nil { return list, err }
  num_runs, err := calculateRuns(response)
  if err != nil { return list, err }
  list = processList(response)
  for i := 2; i <= num_runs; i++ {
    page := strconv.Itoa(i)
    response, err := AcquireJson(session_id, repo_id, search_string(repo_id, resource_id, page))
    if err != nil { return list, err }
    list = slices.Concat(list, processList(response))
  }
  return list, nil
}

func search_string(repo_id, resource_id, page string)string{
  query := fmt.Sprintf(`collection_uri_u_sstr:"/repositories/%s/resources/%s"`, repo_id, resource_id)
  escaped := url.QueryEscape(query)
  return fmt.Sprintf(`search?type[]=top_container&q=%s&fields[]=id&page=%s&page_size=250`, escaped, page)
}

func processList(json []byte)([]string){
  var tclist []string
  list := gjson.GetBytes(json, "results.#.id")
  for _,val := range list.Array() {
    tclist = append(tclist, val.String())
  }
  return tclist
}

func calculateRuns(json []byte) (int, error){
  //250 is aspace's max page results for the search request, not documented
  total_hits := gjson.GetBytes(json, "total_hits")
  thi, err := strconv.Atoi(total_hits.String())
  if err != nil { return -1, err }
  num_runs := thi/250
  rem := thi%250
  if rem > 0 { num_runs++ }
  return num_runs, nil
}

//pulls ils ids out of top container json
func GetTCRefs(record []byte)(string, string){
  var tc TopContainer
  json.Unmarshal(record, &tc)
  return tc.Ils_item, tc.Ils_holding
}

//modifies top container json to add ils ids
func UpdateIlsIds(record []byte, holding_id, item_id string)([]byte, error){
  modified1, err := sjson.SetBytes(record, "ils_holding_id", holding_id)
  if err != nil { slog.Error(err.Error()); return nil, err }
  modified2, err := sjson.SetBytes(modified1, "ils_item_id", item_id)
  if err != nil { slog.Error(err.Error()); return nil, err }
  return modified2, nil
}

type UpdateTCFun func(string, string, string, string, string)(string, error)
// adds ils ids to top container
// requires the ids be passed in
func UpdateTC(repo_id, holding_id, item_id, session_id, tc_id string)(string, error){
  jsonTC, err := AcquireJson(session_id, repo_id, "top_containers/" + tc_id)
  if err != nil { return "", err }
  modified, err := UpdateIlsIds(jsonTC, holding_id, item_id)
  if err != nil { return "", err }
  path := []string{ "repositories", repo_id, "top_containers", tc_id }
  _url, err := AssembleUrl(path)
  if err != nil { return "", err }
  result,err := Update(session_id, _url, string(modified))
  return result, err
}

func GetTC(session, repo_id, tc_id string)(TopContainer, error){
  var tc TopContainer
  jsonTC, err := AcquireJson(session, repo_id, "top_containers/" + tc_id)
  if err != nil{ return tc, err }
  err = json.Unmarshal(jsonTC, &tc)
  if err != nil{ slog.Error(err.Error()); return tc, err}
  return tc, nil
}

// gets tcmaps for all tcs associated with a given resource
func ExtractTCData(session, repo_id, resource_id string)([]map[string]string, []string){
  msgs := []string{}
  tclist,err := TCList(session, repo_id, resource_id)
  if err != nil { msgs = append(msgs, "Unable to acquire TC list: " + err.Error()); return nil, msgs }
  var top_containers []map[string]string
  for _,tc_path := range tclist{
    tc_id := ExtractID(tc_path)
    tc,err := ExtractSingleTC(session, repo_id, tc_id)
    if err != nil {
      msgs = append(msgs, fmt.Sprintf("Unable to acquire %s: %s",tc_id, err.Error()))
    } else {
      top_containers = append(top_containers, tc.Mapify())
    }
  }
  return top_containers, msgs
}

// get tc for a given tc_id
func ExtractSingleTC(session, repo_id, tc_id string)(TopContainer, error){
  var tc TopContainer
  jsonTC, err := AcquireJson(session, repo_id, "top_containers/" + tc_id)
  if err != nil { return tc, err }
  err = json.Unmarshal(jsonTC, &tc)
  if err != nil { return tc, err }
  tc.Boundwith = IsBoundwith(jsonTC)
  if ValidateTCData(tc) != true { return tc, errors.New("TopContainer contains invalid value: " + tc_id) }
  return tc, nil
}

func IsBoundwith(jsontc []byte)bool{
  result := gjson.GetBytes(jsontc, "collection")
  if len(result.Array()) > 1 { return true }
  return false
}

func HasBoundwith(tcmap []map[string]string)bool{
  for _,v := range tcmap{
    if v["boundwith"] == "true" { return true }
  }
  return false
}

// for now, the only field that gets validation is the barcode
func ValidateTCData(tc TopContainer) bool{
  if !validateBarcode(tc.Barcode) { return false }
  //more validations here
  return true
}

func validateBarcode(barcode string) bool{
  re1 := regexp.MustCompile(`[A-Za-z0-9]+`)
  matched1 := re1.Find([]byte(barcode))
  return string(matched1) == barcode
}
