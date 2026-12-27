// Command hacknews is the Android app's entry point.
package main

import (
	"log"

	"github.com/douglarek/hacknews/internal/app"
	"github.com/douglarek/hacknews/internal/hn"
	"github.com/egoist/mygo"
)

func main() {
	api, err := hn.NewClient(hn.Config{})
	if err != nil {
		log.Fatal(err)
	}
	a := app.New(api)
	mygo.App.WhenReady(a.Setup)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
