package aw

import (
  "fmt"
  "strings"
  "errors"
  "os/exec"
  "os"
  "path/filepath"
  "github.com/beevik/etree"
  "log/slog"
)
// converted to go based on work done by gillenc
// see https://github.com/uoregon-libraries/archivesspace-api-toolkit/blob/main/tasks/batch_export_ead_archiveswest.py
func PrepareEad(repo_id string, resource_id string, xml string)(string, string, string, error){
  aw_xml := etree.NewElement("ead")
  as_xml := etree.NewDocument()
  err := as_xml.ReadFromString(xml)
  if err != nil { slog.Error(err.Error()); return "","", "", errors.New("could not read EAD") }

  eadheader_copy := as_xml.FindElement("//eadheader").Copy()
  eadid_val, ark_id, eh_edited := EditEadHeader(eadheader_copy)
  aw_xml.AddChild(eh_edited)

  resource_uri := fmt.Sprintf("https://scua.uoregon.edu/repositories/%s/resources/%s",repo_id, resource_id)
  as_archdesc := as_xml.FindElement("//archdesc")
  aw_archdesc := aw_xml.CreateElement("archdesc")
  for _, attr := range as_archdesc.Attr {
    aw_archdesc.CreateAttr(attr.Key, attr.Value)
  }
  children := []string{"accessrestrict", "controlaccess", "bioghist", "scopecontent"}
  for _, child := range children {
    ch := as_xml.FindElement("//archdesc/" + child)
    if ch != nil {
      aw_archdesc.AddChild(ch.Copy())
    }
  }

  did := as_xml.FindElement("//archdesc/did")
  if did !=  nil {
    did := EditDid(did.Copy(), resource_uri)
    aw_archdesc.AddChild(did)
  }

  filedesc_title := aw_xml.FindElement("//eadheader/filedesc/titlestmt/titleproper").Text()
  dsc := CreateDsc(filedesc_title, resource_uri)
  aw_archdesc.AddChild(dsc)

  otherfindaid := CreateOtherFindAid(resource_uri)
  aw_archdesc.AddChild(otherfindaid)

  d := etree.NewDocumentWithRoot(aw_xml)
  s, err := d.WriteToString()
  if err != nil { slog.Error(err.Error()); return "", "", "", errors.New("could not write EAD to string") }
  return s, eadid_val, ark_id, nil
}

func EditEadHeader(ehcopy *etree.Element)(string, string, *etree.Element){
  ehcopy.RemoveAttr("findaidstatus")
  eadid := ehcopy.FindElement("//eadid")
  eadid.CreateAttr("encodinganalog", "identifier")
  ark_id := ArkId(eadid.SelectAttrValue("url",""))
  eadid.CreateAttr("identifier", ark_id)
  AddressLine(ehcopy.FindElement("//extptr").Parent())
  return eadid.Text(), ark_id, ehcopy
}

func AddressLine(aline *etree.Element){
  extptr := aline.FindElement("//extptr")
  url := extptr.SelectAttrValue("xlink:href", "")
  aline.SetText(url)
  aline.RemoveChild(extptr)
}

func ArkId(url string)string{
  split_ark := strings.Split(url,"ark:")[1]
  ark_id := strings.TrimPrefix(split_ark, "/")
  return ark_id
}

func EditDid(did *etree.Element, resource_uri string)*etree.Element{
  archdesc_title := did.FindElement("//unittitle").Text()
  unittitle := etree.NewElement("unittitle")
  extref := unittitle.CreateElement("extref")
  extref.SetText(archdesc_title)
  cleantitle := strings.Replace(archdesc_title, " ", "-", -1)
  attrs := map[string]string{"title": cleantitle, "show": "new", "href": resource_uri, "actuate": "onrequest"}
  for key, value := range attrs {
    extref.CreateAttr(key, value)
  }
  i := did.FindElement("//unittitle").Index()
  did.RemoveChildAt(i)
  did.InsertChildAt(i, unittitle)
  unitid := did.FindElement("//unitid[@type='aspace_uri']")
  if unitid != nil {
    i := unitid.Index()
    did.RemoveChildAt(i)
  }
  return did
}

func CreateDsc(filedesc_title, resource_uri string)*etree.Element{
  dsc := etree.NewElement("dsc")
  dsc.CreateAttr("type", "analyticover")
  c01 := dsc.CreateElement("c01")
  c01.CreateAttr("level", "otherlevel")
  c01.CreateAttr("otherlevel", "Heading")
  did := c01.CreateElement("did")
  unittitle := did.CreateElement("unittitle")
  extref := unittitle.CreateElement("extref")
  extref.SetText(filedesc_title)
  cleantitle := strings.Replace(filedesc_title, " ", "-", -1)
  attrs := map[string]string{"title": cleantitle, "show": "new", "href": resource_uri, "actuate": "onrequest"}
  for key, value := range attrs {
    extref.CreateAttr(key, value)
  }
  return dsc
}

func CreateOtherFindAid(resource_uri string)*etree.Element{
  otherfindaid := etree.NewElement("otherfindaid")
  p := otherfindaid.CreateElement("p")
  extref := p.CreateElement("extref")
  extref.SetText("See the Current Collection Guide for detailed description and requesting options.")
  cleantitle := "see-current-collection-guide-and-requesting-options"
  attrs := map[string]string{"title": cleantitle, "show": "new", "href": resource_uri, "actuate": "onrequest"}
  for key, value := range attrs {
    extref.CreateAttr(key, value)
  }
  return otherfindaid
}

func CallConversion(xml string)(string, error){
  home_dir := os.Getenv("HOME_DIR")
  converter_location := filepath.Join(home_dir, "aw/converter.php")
  cmd := exec.Command("php", converter_location, xml)
  var out strings.Builder
  cmd.Stdout = &out
  cmd.Run()
  if strings.Contains(out.String(), "error"){
    slog.Error(out.String()); return "", errors.New("unable to complete the awest conversion")
  }
  return out.String(), nil
}
