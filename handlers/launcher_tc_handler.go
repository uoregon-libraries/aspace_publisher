package handlers

import(
  "github.com/labstack/echo/v4"
  "aspace_publisher/as"
  "aspace_publisher/utils"
  "aspace_publisher/file"
  "aspace_publisher/alma"
  "net/http"
  "os"
  "fmt"
)

func LauncherTCHandler1(c echo.Context) error {
  tc_id := c.FormValue("top_container_id")
  repo_id := "2"
  session_id, err := utils.FetchCookieVal(c, "as_session")
  if err != nil { return echo.NewHTTPError(500, "Cannot retrieve session, try redoing login.") }

  tc, err := as.ExtractSingleTC(session_id, repo_id, tc_id)
  if err != nil { return c.String(400, "Could not acquire top container metadata: " + err.Error()) }
  returned_id := as.ExtractID(tc.Uri)
  colls := tc.StringifyColls()
  return c.Render(http.StatusOK, "tc_ops.html", map[string]string{"tc_id": returned_id, "tc_colls": colls, "tc_barcode": tc.Barcode, "session":session_id})

}

func LauncherTCHandler2(c echo.Context) error{

  top_container_id := c.FormValue("tc_id")
  repo_id := "2"
  session_id := c.FormValue("session")
  fname := ""
  workflow := c.FormValue("workflow")
  switch workflow {
  case "update_single_tc":
    fname = UpdateTopContainerSA(top_container_id, session_id, repo_id)
  case "boundwith":
    e_session, err := utils.Encrypt(session_id)
    if err != nil { return c.String(400, "Could not encrypt session") }
    fname = file.Filename()
    err = alma.CallWorker("startAlmaBWJob", map[string]string{ "id": top_container_id, "filename": fname, "session": e_session } )
    if err != nil { return c.String(400, err.Error()) }
  default:
    return c.String(500, "No workflow submitted")
  }
  base_url := os.Getenv("HOME_URL")
  return c.HTML(http.StatusOK, fmt.Sprintf("<p>Relevant updates will be written to <a href=\"%s/reports/%s\">%s</a></p>", base_url, fname, fname))
}