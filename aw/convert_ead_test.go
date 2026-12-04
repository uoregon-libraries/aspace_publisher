package aw

import (
  "testing"
  "bytes"
  "github.com/beevik/etree"
  "github.com/google/go-cmp/cmp"
  xmlcmp "github.com/imflog/xmlcompare"
  "os"
  "path/filepath"
)

func TestEditEadHeader(t *testing.T){
  doc := etree.NewDocument()
  err := doc.ReadFromString(header_fixture1)
  if err != nil { t.Error(err.Error()) }
  
  header := doc.Root()
  eadid_val, ark_id, eh_edited := EditEadHeader(header)
  if eadid_val != "ORU_Coll746.xml" { t.Error("incorrect eadid_val") }
  if ark_id != "80444/xv804414" { t.Error("incorrect eadid_val") }
  var buff bytes.Buffer
  var ws etree.WriteSettings
  eh_edited.WriteTo(&buff, &ws)
  if diff := cmp.Diff(buff.String(), header_fixture2); diff != "" { t.Error("header incorrect: " + diff) }
}

func TestEditDid(t *testing.T){
  doc := etree.NewDocument()
  err := doc.ReadFromString(did_fixture1)
  if err != nil { t.Error(err.Error()) }
  resource_uri := "https://scua.uoregon.edu/repositories/2/resources/2023"
  did := doc.Root()
  edited_did := EditDid(did, resource_uri)
  var buff bytes.Buffer
  var ws etree.WriteSettings
  edited_did.WriteTo(&buff, &ws)
  //if diff := cmp.Diff(buff.String(), did_fixture2); diff != "" { t.Error("did incorrect: " + diff) }
  eq, err := xmlcmp.Equal(buff.String(), did_fixture2)
  if err != nil { t.Error(err) }
  if eq != true { t.Error("did output does not equal expected") }
}

func TestCreateDsc(t *testing.T){
  filedesc_title := "Alexander (Tangren) papers"
  resource_uri := "https://scua.uoregon.edu/repositories/2/resources/2023"
  dsc := CreateDsc(filedesc_title, resource_uri)
  var buff bytes.Buffer
  var ws etree.WriteSettings
  dsc.WriteTo(&buff, &ws)
  eq, err := xmlcmp.Equal(buff.String(), dsc_fixture1)
  if err != nil { t.Error(err) }
  if eq != true { t.Error("dsc output does not equal expected") }
}

func TestCreateOtherFindAid(t *testing.T){
  resource_uri := "https://scua.uoregon.edu/repositories/2/resources/2023"
  ofa := CreateOtherFindAid(resource_uri)
  var buff bytes.Buffer
  var ws etree.WriteSettings
  ofa.WriteTo(&buff, &ws)
  //if diff := cmp.Diff(buff.String(), otherfindaid_fixture1); diff != "" { t.Error("ofa incorrect: " + diff) }
  eq, err := xmlcmp.Equal(buff.String(), otherfindaid_fixture1)
  if err != nil { t.Error(err) }
  if eq != true { t.Error("did output does not equal expected") }
}

func TestPrepareEad(t *testing.T){
  home_dir := os.Getenv("HOME_DIR")
  eadin, err := os.ReadFile(filepath.Join(home_dir, "fixtures/ead_orig.xml"))
  if err != nil { t.Error(err.Error()) }
  eadout, eadid_val, ark_id, err := PrepareEad("2", "2023", string(eadin))
  if err != nil{ t.Error(err.Error()) }
  if eadid_val != "ORU_Coll746.xml" { t.Error("incorrect eadid_val") }
  if ark_id != "80444/xv804414" { t.Error("incorrect eadid_val") }

  aw_xml := etree.NewDocument()
  err = aw_xml.ReadFromString(eadout)
  if err != nil { t.Error(err.Error()) }
  if aw_xml.FindElement("//eadheader") == nil { t.Error("header missing") }
  if aw_xml.FindElement("//archdesc/did") == nil { t.Error("did missing" ) }
  if aw_xml.FindElement("//archdesc/dsc") == nil { t.Error("dsc missing") }
  if aw_xml.FindElement("//archdesc/otherfindaid") == nil { t.Error("otherfindaid missing") }
  if aw_xml.FindElement("//archdesc/accessrestrict") == nil { t.Error("accessrestrict missing") }
  if aw_xml.FindElement("//archdesc/controlaccess") == nil { t.Error("controlaccess missing") }
  if aw_xml.FindElement("//archdesc/bioghist") == nil { t.Error("bioghist missing") }
  if aw_xml.FindElement("//archdesc/scopecontent") == nil { t.Error("scopecontent missing") }
  if aw_xml.FindElement("//archdesc").Attr[0].Key != "level" { t.Error("archdesc attr missing") } 
}

var header_fixture1 = `<eadheader countryencoding="iso3166-1" dateencoding="iso8601" findaidstatus="Preliminary description" langencoding="iso639-2b" repositoryencoding="iso15511"><eadid countrycode="US" mainagencycode="US-ORU" url="http://archiveswest.orbiscascade.org/ark:80444/xv804414">ORU_Coll746.xml</eadid><filedesc><titlestmt><titleproper type="filing">Alexander (Tangren) papers</titleproper><titleproper>Guide to the Tangren Alexander papers <num>Coll 746</num></titleproper><author>Sarah Lueders</author></titlestmt><publicationstmt><publisher>University of Oregon Libraries, Special Collections and University Archives</publisher><p><date>2023</date></p><address><addressline>1299 University of Oregon</addressline><addressline>Eugene, OR 97403-1299</addressline><addressline>spcarref@uoregon.edu</addressline><addressline>URL: <extptr xlink:href="http://libweb.uoregon.edu/speccoll" xlink:show="new" xlink:title="http://libweb.uoregon.edu/speccoll" xlink:type="simple"/></addressline></address></publicationstmt></filedesc><profiledesc><creation>This finding aid was produced using ArchivesSpace on <date>2023-09-13 06:39:33 -0700</date>.</creation><langusage>English</langusage><descrules>Describing Archives: A Content Standard</descrules></profiledesc></eadheader>`

var header_fixture2 = `<eadheader countryencoding="iso3166-1" dateencoding="iso8601" langencoding="iso639-2b" repositoryencoding="iso15511"><eadid countrycode="US" mainagencycode="US-ORU" url="http://archiveswest.orbiscascade.org/ark:80444/xv804414" encodinganalog="identifier" identifier="80444/xv804414">ORU_Coll746.xml</eadid><filedesc><titlestmt><titleproper type="filing">Alexander (Tangren) papers</titleproper><titleproper>Guide to the Tangren Alexander papers <num>Coll 746</num></titleproper><author>Sarah Lueders</author></titlestmt><publicationstmt><publisher>University of Oregon Libraries, Special Collections and University Archives</publisher><p><date>2023</date></p><address><addressline>1299 University of Oregon</addressline><addressline>Eugene, OR 97403-1299</addressline><addressline>spcarref@uoregon.edu</addressline><addressline>http://libweb.uoregon.edu/speccoll</addressline></address></publicationstmt></filedesc><profiledesc><creation>This finding aid was produced using ArchivesSpace on <date>2023-09-13 06:39:33 -0700</date>.</creation><langusage>English</langusage><descrules>Describing Archives: A Content Standard</descrules></profiledesc></eadheader>`

var did_fixture1 = `<did>
    <repository>
      <corpname>University of Oregon Libraries, Special Collections and University Archives</corpname>
    </repository>
    <unittitle>Tangren Alexander papers</unittitle>
    <origination label="Creator">
      <persname authfilenumber="no2008069701" role="cre" rules="rda" source="lcnaf">Alexander, Jean Tangren, 1940-2021</persname>
    </origination>
    <origination label="source">
      <persname role="dnr" rules="dacs" source="local">Alexander, Marcella</persname>
    </origination>
    <origination label="source">
      <persname authfilenumber="no2008069701" role="dnr" rules="rda" source="lcnaf">Alexander, Jean Tangren, 1940-2021</persname>
    </origination>
    <origination label="source">
      <persname authfilenumber="no2022134882" role="dnr" rules="rda" source="lcnaf">Ní Aódagaín, H.</persname>
    </origination>
    <origination label="Creator">
      <persname authfilenumber="n87876359" role="cre" rules="rda" source="lcnaf">Corinne, Tee, 1943-2006</persname>
    </origination>
    <origination label="Creator">
      <corpname authfilenumber="no98067212" role="cre" rules="rda" source="lcnaf">Southern Oregon Women Writers' Group, Gourmet Eating Society and Chorus</corpname>
    </origination>
    <unitid>Coll 746</unitid>
    <physdesc altrender="whole">
      <extent altrender="materialtype spaceoccupied">28.75 linear feet</extent>
      <extent altrender="carrier">21 containers</extent>
      <physfacet>16 record storage boxes; 2 flat boxes; 1 flip-top photo box; 1 photo box; 1 half-manuscript box</physfacet>
    </physdesc>
    <unitdate datechar="creation" normal="1916/2023" type="inclusive">1916-2023</unitdate>
    <abstract id="aspace_2301b99997b5eac3b3dece43260fe84f">Tangren Alexander (1940-2021) was a lesbian feminist philosopher, professor, writer, and doll photographer. The papers include correspondence; writings; teaching materials; event, workshop, and conference materials; doll photography; personal papers; and works by others.</abstract>
    <langmaterial>
      <language langcode="eng" scriptcode="Latn">English</language>
.    </langmaterial>
  </did>`

var did_fixture2 = `<did>
    <repository>
      <corpname>University of Oregon Libraries, Special Collections and University Archives</corpname>
    </repository>
    <unittitle><extref title="Tangren-Alexander-papers" show="new" href="https://scua.uoregon.edu/repositories/2/resources/2023" actuate="onrequest">Tangren Alexander papers</extref></unittitle>
    <origination label="Creator">
      <persname authfilenumber="no2008069701" role="cre" rules="rda" source="lcnaf">Alexander, Jean Tangren, 1940-2021</persname>
    </origination>
    <origination label="source">
      <persname role="dnr" rules="dacs" source="local">Alexander, Marcella</persname>
    </origination>
    <origination label="source">
      <persname authfilenumber="no2008069701" role="dnr" rules="rda" source="lcnaf">Alexander, Jean Tangren, 1940-2021</persname>
    </origination>
    <origination label="source">
      <persname authfilenumber="no2022134882" role="dnr" rules="rda" source="lcnaf">Ní Aódagaín, H.</persname>
    </origination>
    <origination label="Creator">
      <persname authfilenumber="n87876359" role="cre" rules="rda" source="lcnaf">Corinne, Tee, 1943-2006</persname>
    </origination>
    <origination label="Creator">
      <corpname authfilenumber="no98067212" role="cre" rules="rda" source="lcnaf">Southern Oregon Women Writers&apos; Group, Gourmet Eating Society and Chorus</corpname>
    </origination>
    <unitid>Coll 746</unitid>
    <physdesc altrender="whole">
      <extent altrender="materialtype spaceoccupied">28.75 linear feet</extent>
      <extent altrender="carrier">21 containers</extent>
      <physfacet>16 record storage boxes; 2 flat boxes; 1 flip-top photo box; 1 photo box; 1 half-manuscript box</physfacet>
    </physdesc>
    <unitdate datechar="creation" normal="1916/2023" type="inclusive">1916-2023</unitdate>
    <abstract id="aspace_2301b99997b5eac3b3dece43260fe84f">Tangren Alexander (1940-2021) was a lesbian feminist philosopher, professor, writer, and doll photographer. The papers include correspondence; writings; teaching materials; event, workshop, and conference materials; doll photography; personal papers; and works by others.</abstract>
    <langmaterial>
      <language langcode="eng" scriptcode="Latn">English</language>
.    </langmaterial>
  </did>`

var dsc_fixture1 = `<dsc type="analyticover"><c01 level="otherlevel" otherlevel="Heading"><did><unittitle><extref href="https://scua.uoregon.edu/repositories/2/resources/2023" show="new" actuate="onrequest" title="Alexander-(Tangren)-papers">Alexander (Tangren) papers</extref></unittitle></did></c01></dsc>`

var otherfindaid_fixture1 = `<otherfindaid><p><extref actuate="onrequest" title="see-current-collection-guide-and-requesting-options" href="https://scua.uoregon.edu/repositories/2/resources/2023" show="new">See the Current Collection Guide for detailed description and requesting options.</extref></p></otherfindaid>`

//var ead_fixture1 = ``
var ead_fixture2 = ``