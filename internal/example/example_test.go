package example

import "sync"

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
	// @ proof fn implements task{openConn{&conn}} { fn() as run }

	// @ fold openConn{&conn}()
	wgGo(wg, fn /*@, R @*/)

	// @ fold wg.TokenById(R, 0)
	wg.Wait() // @ with: 1/1, seq[pred()]{R}
	// @ unfold sync.InjEval(R, 0)
	// @ unfold openConn{&conn}()
	conn.Run()
	conn.Close()
}

// @ preserves R()
// @ func task(ghost R pred())

// @ preserves wg.WaitGroupP()
// @ requires !wg.WaitMode() && R() && fn implements task{R}
// @ ensures wg.WaitMode() && wg.Token(R)
func wgGo(wg *sync.WaitGroup, fn func() /*@, ghost R pred() @*/) {
	wg.Add(1) // @ with: 1/1, R
	// @ wg.GenerateTokenAndDebt(R)
	// @ wg.Start(1/1, R)
	// @ wg.SetWaitMode(0/1, 1/1)
	go runTask(wg, fn /*@, R @*/)
}

// @ requires fn implements task{R}
// @ requires R() && wg.UnitDebt(R)
func runTask(wg *sync.WaitGroup, fn func() /*@, ghost R pred() @*/) {
	defer wg.Done()
	fn() // @ as task{R}
	// @ wg.PayDebt(R)
}
