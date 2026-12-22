package model

import "fmt"

const redactedSecret = "[redacted]"

type redactedServer Server

func (s Server) String() string {
	return fmt.Sprintf("%+v", s.redacted())
}

func (s Server) GoString() string {
	return fmt.Sprintf("%#v", s.redacted())
}

func (s Server) redacted() redactedServer {
	for _, secret := range []*string{&s.Token, &s.Password} {
		if *secret != "" {
			*secret = redactedSecret
		}
	}
	return redactedServer(s)
}
