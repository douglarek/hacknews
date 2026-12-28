// Command hacknews is the Android app's entry point.
package main

import (
	"log"

	"github.com/douglarek/hacknews/internal/app"
	"github.com/douglarek/hacknews/internal/hn"
	"github.com/douglarek/hacknews/internal/hnweb"
	"github.com/egoist/mygo"
)

func main() {
	api, err := hn.NewClient(hn.Config{})
	if err != nil {
		log.Fatal(err)
	}
	web, err := hnweb.NewClient(hnweb.Config{})
	if err != nil {
		log.Fatal(err)
	}
	a := app.New(api, web)
	mygo.App.WhenReady(a.Setup)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
