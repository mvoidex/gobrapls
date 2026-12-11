package example

import (
	"fmt"
	"sync"
)

func ExampleConnection() {
	conn := New()
	conn.Run()
	conn.Close()
	// conn.Run() // error if uncommented
}

// @ pred openConn(p **Connection) { acc(p) && *p != nil && acc(&(*p).open) && (*p).open }

func ExampleConnection_Run() {
	conn := New() // @ addressable: conn
	wg := new(sync.WaitGroup)
	// @ wg.Init()
	// @ ghost R := openConn{&conn}

	fn := // @ preserves openConn{&conn}()
		func /*@ run @*/ () {
			// @ unfold openConn{&conn}()
			conn.Run()
			// @ fold openConn{&conn}()
		}
	// @ proof fn implements sync.Task{openConn{&conn}} { fn() as run }

	// @ fold openConn{&conn}()
	wg.Go(fn) // @ with: R

	// @ fold wg.TokenById(R, 0)
	wg.Wait() // @ with: 1/1, seq[pred()]{R}
	// @ unfold sync.InjEval(R, 0)
	// @ unfold openConn{&conn}()
	conn.Run()
	conn.Close()
}

func ExampleConfig() {
	cfg := Config{value: "123"} // @ addressable: cfg
	err := cfg.Validate()       // uncomment to gobra error
	if err != nil {
		return
	}
	fmt.Println(cfg.Num())
}
