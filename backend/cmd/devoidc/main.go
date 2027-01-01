// Command devoidc runs a stand-in for Google sign-in on localhost, for local development.
//
//	go run ./cmd/devoidc
//
// Point the server at it with auth.google.issuer: http://localhost:9099 and the same client id
// and secret. The sign-in page accepts any email address, so it must never be exposed.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"

	"moneyball/backend/internal/devoidc"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9099", "listen address (keep it on localhost)")
	id := flag.String("client-id", "dev-client", "OAuth client id")
	secret := flag.String("client-secret", "dev-secret", "OAuth client secret")
	flag.Parse()

	s := devoidc.New(*id, *secret)
	s.Issuer = "http://" + *addr
	fmt.Printf("dev identity provider on %s\n  issuer:        %s\n  client id:     %s\n  client secret: %s\n", *addr, s.Issuer, *id, *secret)
	log.Fatal(http.ListenAndServe(*addr, s))
}
