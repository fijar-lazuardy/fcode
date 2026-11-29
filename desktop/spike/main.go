// Spike is the go/no-go gate for the MyGo desktop client (desktop plan,
// Chunk 0): a sidebar and a chat in a split, 2,000 messages in a list that
// follows its end, fake tokens streamed into markdown.Stream through
// Window.Update, and a composer that sends on Enter.
//
//	go tool mygo dev
//	go run . -stream   # stream replies back to back, for RSS while streaming
package main

import (
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type message struct {
	id   int
	mine bool
	text string
	done bool
}

type thread struct {
	id       string
	title    string
	messages []*message
	list     ui.ListState
}

type app struct {
	win          *mygo.Window
	threads      []*thread
	selected     string
	sidebarWidth float32
	draft        string
	md           markdown.Options
	next         int
	streaming    *message
	loop         bool
}

func newApp(seed int) *app {
	a := &app{sidebarWidth: 240}
	for t := range 5 {
		th := &thread{id: fmt.Sprintf("t%d", t), title: fmt.Sprintf("Thread %d", t+1)}
		n := 20
		if t == 0 {
			n = seed
		}
		for i := range n {
			a.next++
			mine := i%2 == 0
			text := fmt.Sprintf("Message %d: what does `foo()` do?", i)
			if !mine {
				text = replies[i%len(replies)]
			}
			th.messages = append(th.messages, &message{id: a.next, mine: mine, text: text, done: true})
		}
		a.threads = append(a.threads, th)
	}
	a.selected = a.threads[0].id
	return a
}

func (a *app) current() *thread {
	for _, t := range a.threads {
		if t.id == a.selected {
			return t
		}
	}
	return a.threads[0]
}

func (a *app) view(c *ui.Context) {
	ui.Split(c, &a.sidebarWidth, func() { a.sidebar(c) }, func() { a.chat(c) }).SplitReset(240).Fill()
}

func (a *app) sidebar(c *ui.Context) {
	ui.Sidebar(c, &a.selected, func() {
		ui.SidebarSection(c, "fcode", nil, func() {
			for _, t := range a.threads {
				ui.SidebarItem(c, t.id, nil, t.title).Children(func() {
					ui.Badge(c, fmt.Sprint(len(t.messages)))
				})
			}
		})
	}).Fill()
}

func (a *app) chat(c *ui.Context) {
	t := c.Theme()
	th := a.current()
	th.list.Key = func(i int) any { return th.messages[i].id }
	th.list.FollowEnd = true
	th.list.FollowAnimation = &ui.Smooth
	ui.Column(c).Fill().Children(func() {
		ui.List(c.Key(th.id), &th.list, len(th.messages), func(i int) {
			a.message(c, th.messages[i])
		}).Grow(1).Padding(16, 20).Gap(16).Justify(ui.End)
		if !th.list.AtEnd() {
			ui.Row(c).Padding(0, 20).Children(func() {
				if ui.Button(c, "Jump to latest").Clicked() {
					th.list.ScrollToEnd()
				}
			})
		}
		ui.Row(c).Gap(8).Padding(12, 20).AlignItems(ui.End).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			ui.TextArea(c, &a.draft).Placeholder("Message (Enter sends, Shift+Enter breaks the line)").
				Lines(1, 8).Grow(1).AutoFocus().OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					if text := strings.TrimSpace(k.Text()); text != "" {
						a.send(text)
						k.SetText("")
					}
					return true
				}
				return false
			})
			if a.streaming != nil && ui.Button(c, "Stop").Clicked() {
				a.streaming.done = true
				a.streaming = nil
			}
		})
	})
}

func (a *app) message(c *ui.Context, m *message) {
	t := c.Theme()
	if m.mine {
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			ui.Text(c, m.text).Selectable().Padding(8, 12).Radius(14).Background(t.Surface).MaxWidth(520)
		})
		return
	}
	ui.Column(c).MaxWidth(760).Children(func() {
		if m.done {
			markdown.View(c, m.text, &a.md)
		} else {
			markdown.Stream(c, m.text, &a.md)
		}
	})
}

// send runs on the UI thread: it appends the user's message and a reply
// that a goroutine streams in, as the server's deltas will.
func (a *app) send(text string) {
	if a.streaming != nil {
		return
	}
	th := a.current()
	a.next++
	th.messages = append(th.messages, &message{id: a.next, mine: true, text: text, done: true})
	a.next++
	reply := &message{id: a.next}
	th.messages = append(th.messages, reply)
	src := replies[a.next%len(replies)]
	if a.win == nil { // in tests
		reply.text, reply.done = src, true
		return
	}
	a.streaming = reply
	go a.stream(reply, src)
}

func (a *app) stream(reply *message, src string) {
	for i := 0; i < len(src); {
		n := min(len(src)-i, 2+rand.IntN(7))
		for n < len(src)-i && src[i+n]&0xC0 == 0x80 {
			n++
		}
		i += n
		text := src[:i]
		time.Sleep(time.Duration(8+rand.IntN(30)) * time.Millisecond)
		stopped := false
		a.win.Update(func() {
			if reply.done {
				stopped = true
				return
			}
			reply.text = text
		})
		if stopped {
			return
		}
	}
	a.win.Update(func() {
		reply.done = true
		if a.streaming == reply {
			a.streaming = nil
		}
		if a.loop {
			a.send("again")
		}
	})
}

var replies = []string{
	"Here is a minimal **LRU cache** in Go, safe for concurrent use:\n\n" +
		"```go\ntype LRU struct {\n\tmu    sync.Mutex\n\tcap   int\n\titems map[string]*list.Element\n\torder *list.List\n}\n\n" +
		"func (c *LRU) Get(key string) (any, bool) {\n\tc.mu.Lock()\n\tdefer c.mu.Unlock()\n\tif e, ok := c.items[key]; ok {\n\t\tc.order.MoveToFront(e)\n\t\treturn e.Value.(*entry).value, true\n\t}\n\treturn nil, false\n}\n```\n\n" +
		"A few things to note:\n\n1. `container/list` keeps the order of use in O(1).\n2. The mutex makes `Get` a writer too, since it moves the entry.\n3. For heavy read traffic, consider **sharding** by key hash.\n",
	"## Comparing the options\n\n| Strategy | Read latency | Staleness | Complexity |\n|---|--:|:-:|---|\n| No cache | ~41 ms | none | trivial |\n| Cache-aside | ~0.2 ms | medium | low |\n| Write-through | ~0.2 ms | low | medium |\n\n" +
		"> **Tip:** start with *cache-aside*; move to write-through once staleness bites.\n",
	"I read `apps/server/src/ws.ts` and the handler acks each chunk before the next is sent. " +
		"The fix is to keep the ack in the stream loop:\n\n- [x] Find the stall\n- [ ] Add a test that the stream stalls without acks\n",
}

func main() {
	stream := flag.Bool("stream", false, "stream replies back to back")
	seed := flag.Int("messages", 2000, "messages in the first thread")
	atOnce := flag.Bool("atonce", false, "show tokens as they come, without the paced fade")
	flag.Parse()
	a := newApp(*seed)
	a.loop = *stream
	if *atOnce {
		a.md.Reveal = &markdown.Reveal{Unit: markdown.AtOnce}
	}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "fcode spike",
			Width:     1100,
			Height:    760,
			MinWidth:  480,
			MinHeight: 360,
			Content:   ui.View(a.view),
		})
		if a.loop {
			a.send("start")
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
