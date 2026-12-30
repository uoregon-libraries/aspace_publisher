package main

import (
  "aspace_publisher/handlers"
  "github.com/labstack/echo/v4"
  "github.com/labstack/echo/v4/middleware"
  slogecho "github.com/samber/slog-echo"
  "github.com/DeRuina/timberjack"
  "os"
  "log"
  "log/slog"
  "html/template"
  "io"
  "errors"
)

func main(){
  e := echo.New()
  logmode := os.Getenv("LOGMODE")
  path := os.Getenv("HOME_DIR")
  var logging *slog.Logger
  if logmode == "file" {
    logr := &timberjack.Logger{
    Filename:   path + "logs/app.log", // path of log file
    MaxSize:    50, // file size in MB
    MaxBackups: 7, // number of files to retain
    MaxAge:     8, // how long (in days) to retain files
    Compression: "gzip", // archive files?
    LocalTime:  true, // re timestamps
    RotateAt: []string{"00:00"},
    }
    logging = slog.New(slog.NewJSONHandler(logr, nil))
  } else { logging = slog.New(slog.NewJSONHandler(os.Stdout, nil)) }
  slog.SetDefault(logging)

  e.Use(slogecho.New(logging))
  e.Use(middleware.Recover())

  templates := make(map[string]*template.Template)
  templates["resource_ops.html"] = template.Must(template.ParseFiles("views/resource_ops.html"))
  templates["tc_ops.html"] = template.Must(template.ParseFiles("views/tc_ops.html"))
  e.Renderer = &TemplateRegistry{
    templates: templates,
  }

  e.GET("/version", handlers.VersionHandler)
  e.File("/as/login.html", path + "views/as/login.html") // as/login.html
  e.POST("login", handlers.AspaceLoginHandler)
  e.POST("/ead/validate/:id", handlers.ValidateEadHandler)
  e.GET("/ead/convert/:id", handlers.ConvertEadHandler)
  e.POST("/ead/upload/:id", handlers.UploadEadHandler)
  e.POST("/oclc/crup/:id", handlers.OclcCrupHandler)
  e.POST("/oclc/validate/:id", handlers.OclcValidateHandler)
  e.File("/as/do.html", path + "views/as/do.html") //urlpath,directorypath, uploads/do.html
  e.POST("/upload_do", handlers.UploadDigitalObjectsHandler)
  e.Static("/reports", "views/reports")
  e.POST("/alma/crup/:id", handlers.AlmaCrupHandler)
  e.File("/bw_launch.html", path + "views/alma/boundwith.html")
  e.POST("/alma/boundwith", handlers.AlmaBWHandler)
  e.GET("/test/status/:status", handlers.StatusHandler)
  e.GET("/reportlist", handlers.DisplayReportsHandler)

  e.File("/launch.html", path + "views/launch.html")
  e.POST("/launcher1", handlers.LauncherHandler1)
  e.POST("/launcher2", handlers.LauncherHandler2)
  e.File("/launch_tc.html", path + "views/launch_tc.html")
  e.POST("/launcher1_tc", handlers.LauncherTCHandler1)
  e.POST("/launcher2_tc", handlers.LauncherTCHandler2)

  e.GET("/test/trigger_ltn/:id", handlers.TriggerLTN)
  log.Fatal(e.Start(os.Getenv("PORT")))

}

// Define the template registry struct
type TemplateRegistry struct {
  templates map[string]*template.Template
}

// Implement e.Renderer interface
func (t *TemplateRegistry) Render(w io.Writer, name string, data interface{}, c echo.Context) error {
  tmpl, ok := t.templates[name]
  if !ok {
    err := errors.New("Template not found -> " + name)
    return err
  }
  return tmpl.ExecuteTemplate(w, name, data)
}