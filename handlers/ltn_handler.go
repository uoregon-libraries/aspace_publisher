package handlers

import (
  "github.com/labstack/echo/v4"
  "aspace_publisher/alma"
  "aspace_publisher/file"
  "net/http"
  "os"
  "fmt"
)

func TriggerLTN(c echo.Context) error{
  var args alma.ProcessArgs
  args.Mms_id = c.Param("id")
  args.Filename = file.Filename()

  alma.CallWorker("startLTNJob", map[string]string{ "id": args.Mms_id, "filename": args.Filename })

  base_url := os.Getenv("HOME_URL")
  return c.HTML(http.StatusOK, fmt.Sprintf("<p>Relevant updates will be written to <a href=\"%s/reports/%s\">%s</a></p>", base_url, args.Filename, args.Filename))
}
