package sourcegate

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hironow/skills/core-shell-gate/assets/core-shell-gate/core"
)

func TestSourcePingpong(t *testing.T) {
	for _, tc := range []struct{ lang, ext, domain, shell, expr string }{
		{"ts", "ts", "export const decide=(n:number)=>n>0", `import {readFileSync as read} from "node:fs";
import {decide} from "./domain";
function run(){ read("a"); decide(1); read("b"); return decide(2); }
function split(flag:boolean){ if(flag){ read("a"); decide(1); }else{ read("b"); decide(2); } }`, "decide(2)"},
		{"js", "js", "exports.decide=n=>n>0", `const fs = "local-adapter"; const api=require(fs); const disk=require("node:fs");
const domain=require("./domain");
function caught(){try{}catch(disk){disk.readFileSync("a");domain.decide(1);disk.readFileSync("b");domain.decide(2)}}
function dynamic(){api.readFileSync("a");domain.decide(1);api.readFileSync("b");domain.decide(2)}
function run(){disk.readFileSync("a"); domain.decide(1); disk.writeFileSync("b",""); return domain.decide(2)}
function shadow(disk){disk.readFileSync("a");domain.decide(1);disk.readFileSync("b");domain.decide(2)}`, "domain.decide(2)"},
		{"python", "py", "def decide(n): return n > 0", "from domain import decide\ndef run():\n    open('a')\n    decide(1)\n    open('b')\n    return decide(2)\ndef shadow(open):\n    open('a'); decide(1); open('b'); decide(2)\ndef other(provider):\n    with provider() as open:\n        open('a'); decide(1); open('b'); decide(2)\ndef loop(callbacks):\n    for open in callbacks:\n        open('a'); decide(1); open('b'); decide(2)\ndef local():\n    from math import floor as open\n    open('a'); decide(1); open('b'); decide(2)", "decide(2)"},
		{"rust", "rs", "pub fn decide(n:i32)->bool {n>0}", `use crate::domain::decide;
use std::fs as files;
fn run(){let a=files::read("a"); decide(1); files::read("b"); decide(2);}
fn unreachable(){ loop {break; files::read("a");decide(1);files::read("b");decide(2);} }
fn split(flag:bool){if flag {files::read("a"); decide(1);}else{files::read("b");decide(2);}}`, "decide(2)"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			domain, app := "domain."+tc.ext, "app."+tc.ext
			files := fstest.MapFS{domain: {Data: []byte(tc.domain)}, app: {Data: []byte(tc.shell)}}
			got, err := Run(files, tc.lang, []string{domain}, []string{app}, nil, nil)
			want := core.NewKey(app, "run", tc.expr, core.KindPingpong)
			if err != nil || strings.Count(strings.Join(got.Problems, "\n"), "\tpingpong ") != 1 || !strings.Contains(strings.Join(got.Problems, "\n"), want.String()) {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}

// Each function is one path shape; want lists every call reported, as
// "function call".
func TestSourcePingpongFollowsEachPath(t *testing.T) {
	for _, tc := range []struct {
		lang, ext, domain, shell string
		want                     []string
	}{
		{
			"ts", "ts", "export const decide=(n:number)=>n>0", `import {readFileSync as read} from "node:fs";
import {decide} from "./domain";
function nested(flag:boolean){ read("a"); decide(1); if(flag){ read("b"); decide(2); } }
function after(xs:string[]){ read("a"); decide(3); for(const x of xs){ read(x); } decide(4); }
function twice(xs:string[]){ for(const x of xs){ read(x); decide(5); } }
function kept(flag:boolean){ if(flag){ read("a"); decide(6); }else{ read("b"); } decide(7); }
function cases(k:number){ read("a"); decide(8); switch(k){ case 1: read("b"); case 2: decide(9); break; default: decide(10); } }
function caught(){ try{ read("a"); decide(11); read("b"); }catch(e){ decide(12); } }
function finished(){ try{ read("a"); decide(13); return read("b"); }finally{ decide(14); } }
function returned(flag:boolean){ read("a"); decide(15); if(flag){ return; } read("b"); decide(16); }
function stopped(flag:boolean){ read("a"); decide(17); read("b"); if(flag){ return; }else{ throw new Error(); } decide(18); }
function labeled(xs:string[]){ outer: for(const x of xs){ read(x); decide(19); for(;;){ continue outer; } } }
function lazy(flag:boolean){ read("a"); decide(20); flag && read("b"); decide(21); }
function chosen(flag:boolean){ read("a"); decide(22); const v = flag ? read("b") : 0; decide(23); }
function looped(){ read("a"); decide(24); do { read("b"); } while(false); decide(25); }
function forever(){ read("a"); decide(26); read("b"); while(true){ } decide(27); }
function later(){ read("a"); decide(28); read("b"); const f = () => decide(29); }
function guarded(ok:boolean){ read("a"); decide(30); read("b"); ok && decide(31); decide(32); }
function cleaned(){ try{ read("a"); decide(33); return read("b"); }catch(e){ return; }finally{ decide(34); } }
function blocked(flag:boolean){ read("a"); decide(35); found: { if(flag){ read("b"); break found; } return; } decide(36); }
function rethrown(){ try{ try{ read("a"); decide(37); read("b"); }finally{ } }catch(e){ decide(38); } }
function picked(k:number){ read("a"); decide(39); for(;;){ switch(k){ case 1: read("b"); break; } decide(40); return; } }
function listed(){ read("a"); decide(41); for(const x of read("b")){ } decide(42); }
function made(){ read("a"); decide(43); const g = function*(){ read("b"); decide(44); }; const h = function*(){ read("c"); decide(45); read("d"); decide(46); }; const k = function*(read:any){ read("x"); decide(47); read("y"); decide(48); }; }`,
			[]string{"nested decide(2)", "after decide(4)", "twice decide(5)", "cases decide(9)", "caught decide(12)", "finished decide(14)", "returned decide(16)", "labeled decide(19)", "lazy decide(21)", "chosen decide(23)", "looped decide(25)", "guarded decide(31)", "guarded decide(32)", "cleaned decide(34)", "blocked decide(36)", "rethrown decide(38)", "picked decide(40)", "listed decide(42)", "made decide(46)"},
		},
		{
			"js", "js", "exports.decide=n=>n>0", `const disk=require("node:fs");
const domain=require("./domain");
function nested(flag){ disk.readFileSync("a"); domain.decide(1); if(flag){ disk.readFileSync("b"); domain.decide(2); } }
function after(xs){ disk.readFileSync("a"); domain.decide(3); while(xs.length){ disk.readFileSync(xs.pop()); } domain.decide(4); }
function kept(flag){ if(flag){ disk.readFileSync("a"); domain.decide(5); }else{ disk.readFileSync("b"); } domain.decide(6); }
function caught(){ try{ disk.readFileSync("a"); }catch(disk){ disk.readFileSync("b"); domain.decide(7); disk.readFileSync("c"); domain.decide(8); } }`,
			[]string{"nested domain.decide(2)", "after domain.decide(4)"},
		},
		{
			"python", "py", "def decide(n): return n > 0", `from domain import decide
def nested(flag):
    open('a'); decide(1)
    if flag:
        open('b'); decide(2)
def after(xs):
    open('a'); decide(3)
    for x in xs:
        open(x)
    decide(4)
def kept(flag):
    if flag:
        open('a'); decide(5)
    else:
        open('b')
    decide(6)
def chained(k):
    open('a'); decide(7)
    if k == 1:
        pass
    elif k == 2:
        open('b')
    else:
        return
    decide(8)
def searched(xs):
    open('a'); decide(9)
    for x in xs:
        if x:
            break
    else:
        open('b')
    decide(10)
def waited(flag):
    open('a'); decide(11)
    while flag:
        return
    else:
        open('b')
    decide(12)
def handled():
    try:
        open('a'); decide(13); open('b')
    except OSError:
        decide(14)
def otherwise():
    try:
        open('a')
    except OSError:
        return
    else:
        decide(15); open('b')
    finally:
        decide(16)
def opened():
    open('a'); decide(17)
    with open('b') as fh:
        decide(18)
def matched(k):
    open('a'); decide(19)
    match k:
        case 1:
            open('b')
        case _:
            return
    decide(20)
def partial(k):
    open('a'); decide(21); open('b')
    match k:
        case 1:
            return
    decide(22)
def complete(k):
    open('a'); decide(23); open('b')
    match k:
        case 1:
            return
        case _:
            return
    decide(24)
def guarded(k, flag):
    open('a'); decide(25); open('b')
    match k:
        case _ if flag:
            return
    decide(26)
def lazy(ok):
    open('a'); decide(27); open('b')
    ok and decide(28)
    decide(29)
def chosen(flag):
    open('a'); decide(30)
    v = open('b') if flag else None
    decide(31)
def stopped(flag):
    open('a'); decide(32); open('b')
    if flag:
        return
    else:
        raise ValueError()
    decide(33)
def captured(k):
    open('a'); decide(34); open('b')
    match k:
        case 1:
            return
        case other:
            return
    decide(35)
def valued(k):
    open('a'); decide(36); open('b')
    match k:
        case a.b:
            return
    decide(37)
def escaped():
    try:
        open('a'); decide(38); open('b'); decide(39)
    except KeyError:
        decide(40)
    finally:
        decide(41)
def reraised():
    try:
        try:
            open('a'); decide(42); open('b')
        except KeyError:
            pass
    except OSError:
        decide(43)`,
			[]string{"nested decide(2)", "after decide(4)", "chained decide(8)", "searched decide(10)", "waited decide(12)", "handled decide(14)", "otherwise decide(16)", "opened decide(18)", "matched decide(20)", "partial decide(22)", "guarded decide(26)", "lazy decide(28)", "lazy decide(29)", "chosen decide(31)", "valued decide(37)", "escaped decide(39)", "escaped decide(40)", "escaped decide(41)", "reraised decide(43)"},
		},
		{
			"rust", "rs", "pub fn decide(n:i32)->bool {n>0} pub fn read(p:&str)->bool {p.is_empty()}", `use crate::domain::decide;
use std::fs as files;
fn nested(flag: bool) { files::read("a"); decide(1); if flag { files::read("b"); decide(2); } }
fn after(xs: Vec<&str>) { files::read("a"); decide(3); for x in xs { files::read(x); } decide(4); }
fn kept(flag: bool) { if flag { files::read("a"); decide(5); } else { files::read("b"); } decide(6); }
fn matched(k: i32) { files::read("a"); decide(7); match k { 1 => { files::read("b"); } _ => return, } decide(8); }
fn armed(k: i32) { files::read("a"); decide(9); files::read("b"); match k { 1 => return, _ => return, } decide(10); }
fn labeled(xs: Vec<&str>) { 'outer: for x in xs { files::read(x); decide(11); loop { continue 'outer; } } }
fn forever() { files::read("a"); decide(12); files::read("b"); loop { } decide(13); }
fn waited(flag: bool) { files::read("a"); decide(14); while flag { files::read("b"); } decide(15); }
fn bound(flag: bool) { files::read("a"); decide(16); let v = if flag { files::read("b") } else { files::read("c") }; decide(17); }
fn otherwise(v: Option<i32>) { files::read("a"); decide(18); files::read("b"); let Some(x) = v else { return; }; decide(19); }
fn lazy(ok: bool) { files::read("a"); decide(20); files::read("b"); ok && decide(21); decide(22); }
fn shadowed() { files::read("a"); decide(23); { use crate::domain as files; files::read("b"); } decide(24); }
fn rebound() { files::read("a"); decide(25); let files = 1; files::read("b"); decide(26); }
fn closure() { files::read("a"); decide(27); files::read("b"); let f = || decide(28); }
fn closed() { let f = || { files::read("a"); decide(29); files::read("b"); decide(30); }; }
fn tried() -> std::io::Result<()> { files::read("a")?; decide(31); files::read("b")?; decide(32); Ok(()) }
fn broke() { files::read("a"); decide(33); let n = loop { break files::read("b"); }; decide(34); }
fn listed() { files::read("a"); decide(35); for x in files::read("b") { } decide(36); }
fn spun(flag: bool) { while flag { files::read("a"); decide(37); } }
fn spin() { files::read("a"); decide(38); files::read("b"); while true { } decide(39); }
fn bailed(bad: bool, k: i32) { files::read("a"); decide(40); if bad { files::read("b"); panic!("x"); } match k { 1 => { files::read("c"); unreachable!(); } 2 => { files::read("d"); todo!(); } 3 => { files::read("e"); unimplemented!(); } _ => {} } decide(41); }`,
			[]string{"nested decide(2)", "after decide(4)", "matched decide(8)", "labeled decide(11)", "waited decide(15)", "bound decide(17)", "otherwise decide(19)", "lazy decide(21)", "lazy decide(22)", "closed decide(30)", "tried decide(32)", "broke decide(34)", "listed decide(36)", "spun decide(37)"},
		},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			checkPingpong(t, tc.lang, tc.ext, tc.domain, tc.shell, nil, tc.want)
		})
	}
}

// A call core may not make is I/O: a name imported from a module core may
// not import, a name core may not call, and a method reached through a
// field of this or self. Each function is one case; want lists every call
// reported, as "function call".
func TestSourcePingpongWidensIO(t *testing.T) {
	for _, tc := range []struct {
		lang, ext, domain, shell string
		allow, want              []string
	}{
		{
			"ts", "ts", "export const decide=(n:number)=>n>0", `import {decide} from "./domain";
import express from "express";
import * as pg from "pg";
import {join} from "node:path";
import {render} from "./view";
class Handler {
  constructor(private repo: any, private notify: any) {}
  shape(n: number){ return n + 1 }
  field(){ this.repo.load("a"); decide(1); this.repo.save("b"); decide(2); }
  injected(){ this.notify("a"); decide(3); this.notify("b"); decide(4); }
  own(){ this.shape(1); decide(5); this.shape(2); decide(6); }
}
function imported(){ pg.query("a"); decide(7); express(); decide(8); }
function sibling(){ render("a"); decide(9); render("b"); decide(10); }
function builtin(){ fetch("a"); decide(11); console.log("b"); decide(12); }
function allowed(){ join("a"); decide(13); join("b"); decide(14); }
function shadowed(fetch: any, console: any){ fetch("a"); decide(15); console.log("b"); decide(16); }
function local(){ const pg = {query(s: string){ return s }}; pg.query("a"); decide(17); pg.query("b"); decide(18); }`,
			[]string{"node:path"},
			[]string{"field decide(2)", "injected decide(4)", "imported decide(8)", "sibling decide(10)", "builtin decide(12)"},
		},
		{
			"js", "js", "exports.decide=n=>n>0", `const domain = require("./domain");
const axios = require("axios");
const {readFile} = require("node:fs/promises");
function required(){ axios.get("a"); domain.decide(1); readFile("b"); domain.decide(2); }
function timed(){ Date.now(); domain.decide(3); setTimeout(() => 0); domain.decide(4); }
function parsed(){ Date.parse("a"); domain.decide(5); Math.max(1, 2); Date.parse("b"); domain.decide(6); }
function held(){ this.client.get("a"); domain.decide(7); this.client.put("b"); domain.decide(8); }
function lazy(){ const fs = require("node:fs"); fs.readFileSync("a"); domain.decide(9); fs.readFileSync("b"); domain.decide(10); }
function lazycore(){ const d = require("./domain"); fetch("a"); domain.decide(11); d.decide(0); domain.decide(12); }`,
			nil,
			[]string{"required domain.decide(2)", "timed domain.decide(4)", "held domain.decide(8)", "lazy domain.decide(10)"},
		},
		{
			"python", "py", "def decide(n): return n > 0", `import requests
import os.path
import math
from domain import decide
from http import client as http
from . import helpers
class Sync:
    def __init__(self, client):
        self.client = client
    def shape(self, n):
        return n + 1
    @staticmethod
    def scale(n):
        return n * 2
    def run(self, url):
        self.client.get(url); decide(1); requests.get(url); decide(2)
    def own(self):
        self.shape(1); decide(3); self.shape(2); decide(4)
    def static(self):
        self.scale(1); decide(13); self.scale(2); decide(14)
def paths(p):
    os.path.exists(p); decide(5); http.HTTPConnection(p); decide(6)
def pure(n):
    math.floor(n); decide(7); math.ceil(n); decide(8)
def builtin():
    print('a'); decide(9); input(); decide(10)
def relative():
    helpers.run(); decide(11); helpers.run(); decide(12)
def local_io(url):
    import time
    from requests import get
    time.sleep(1); decide(15); get(url); decide(16)
def local_math(n):
    import math as m
    m.floor(n); decide(17); m.ceil(n); decide(18)
def local_from(n):
    from math import floor
    floor(n); decide(19); floor(n); decide(20)`,
			nil,
			[]string{"run decide(2)", "paths decide(6)", "builtin decide(10)", "relative decide(12)", "local_io decide(16)"},
		},
		{
			"rust", "rs", "pub fn decide(n:i32)->bool {n>0}", `use crate::domain::decide;
use reqwest::Client;
use std::collections::HashMap;
use std::env;
struct Sync { client: Client }
impl Sync {
    fn shape(&self, n: i32) -> i32 { n + 1 }
    fn run(&self) { self.client.get("a"); decide(1); self.client.post("b"); decide(2); }
    fn own(&self) { self.shape(1); decide(3); self.shape(2); decide(4); }
}
fn used() { Client::new(); decide(5); env::var("X"); decide(6); }
fn allowed() { let m: HashMap<i32, i32> = HashMap::new(); decide(7); HashMap::new(); decide(8); }
fn printed() { println!("a"); decide(9); println!("b"); decide(10); }
fn pathed() { std::fs::read("a"); decide(11); std::process::id(); decide(12); }`,
			nil,
			[]string{"run decide(2)", "used decide(6)", "printed decide(10)", "pathed decide(12)"},
		},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			checkPingpong(t, tc.lang, tc.ext, tc.domain, tc.shell, tc.allow, tc.want)
		})
	}
}

// Shells close to real ones: an await is I/O unless it waits on core, on
// Promise.resolve or Promise.reject, or on a function of the file; a call of
// a function of the file is I/O when its body does I/O, through other
// functions of the file too, in any order. want lists every call reported,
// as "function call".
func TestSourcePingpongRealShells(t *testing.T) {
	for _, tc := range []struct {
		lang, ext, domain, shell string
		want                     []string
	}{
		{
			"ts", "ts", "export const decide=(n:any)=>n", `import {decide} from "./domain";
function shape(n: number){ return n + 1 }
async function settle(n: number){ return shape(n) }
export function louder(s: string){ loud(s) }
function loud(s: string){ console.log(s) }
function quiet(loud: any){ loud("x") }
class Handler {
  constructor(private repo: any) {}
  tidy(n: number){ return shape(n) }
  neat(n: number){ return this.tidy(n) }
  async fetchAll(id: string){ return this.repo.load(id) }
  async handle(req: any, res: any){ const a = await this.repo.load(req.params.id); const ok = decide(a); await this.repo.save(ok); res.json(decide(2)); }
  async calm(req: any){ await this.repo.load(req.id); decide(3); shape(4); this.neat(5); quiet(loud); req.fetchAll(5); await settle(6); await Promise.resolve(7); await decide(8); decide(20); }
  async loudly(req: any){ await this.repo.load(req.id); decide(9); console.log("x"); decide(10); }
  async chained(req: any){ await this.repo.load(req.id); decide(11); louder("x"); decide(12); }
  async through(){ await this.fetchAll("x"); decide(13); await this.fetchAll("y"); decide(14); }
  async waited(p: Promise<number>){ decide(15); await p; decide(16); await p; decide(17); }
  async rescued(p: Promise<number>){ await p; decide(18); try { await p } catch (e) { decide(19) } }
}`,
			[]string{"handle decide(2)", "loudly decide(10)", "chained decide(12)", "through decide(14)", "waited decide(17)", "rescued decide(19)"},
		},
		{
			"js", "js", "exports.decide=n=>n>0", `const domain = require("./domain");
const pure = (n) => n + 1;
const log = (s) => console.log(s);
const warn = function (s) { console.warn(s) };
async function sync(url){ const r = await fetch(url); domain.decide(1); await fetch(url); domain.decide(2); }
async function calm(url){ await fetch(url); domain.decide(3); pure(4); await Promise.resolve(5); try { await Promise.reject(6) } catch (e) {} domain.decide(6); await fetch(url); pure(7); }
async function loud(url){ await fetch(url); domain.decide(7); console.log(url); domain.decide(8); }
async function relay(url){ await fetch(url); domain.decide(9); log(url); domain.decide(10); warn(url); domain.decide(11); }`,
			[]string{"sync domain.decide(2)", "loud domain.decide(8)", "relay domain.decide(10)", "relay domain.decide(11)"},
		},
		{
			"python", "py", "def decide(n): return n", `import requests
from domain import decide
def logged(f):
    return f
def shape(n):
    return n + 1
async def settle(n):
    return shape(n)
@logged
def loud(s):
    print(s)
class Sync:
    def __init__(self, client):
        self.client = client
    def tidy(self, n):
        return shape(n)
    def fetch(self, url):
        return self.client.get(url)
    def run(self, url):
        a = self.client.get(url); decide(a); b = requests.get(url); return decide(b)
    async def calm(self, url):
        self.client.get(url); decide(1); shape(2); self.tidy(3); await settle(4); decide(5)
    def chatty(self, url):
        self.client.get(url); decide(6); loud(url); decide(7)
    def through(self, url):
        self.fetch(url); decide(8); self.fetch(url); decide(9)
    async def waited(self, task):
        decide(10); await task; decide(11); await task; decide(12)`,
			[]string{"run decide(b)", "chatty decide(7)", "through decide(9)", "waited decide(12)"},
		},
		{
			"rust", "rs", "pub fn decide(n:i32)->bool {n>0}", `use crate::domain::decide;
fn shape(n: i32) -> i32 { n + 1 }
async fn settle(n: i32) -> i32 { shape(n) }
fn loud(s: &str) { println!("{}", s); }
fn quiet(loud: fn(&str)) { loud("x"); }
struct Repo { client: reqwest::Client }
impl Repo {
    async fn fetch(&self, url: &str) { self.client.get(url).send().await; }
    async fn through(&self, url: &str) { self.fetch(url).await; decide(9); self.fetch(url).await; decide(10); }
}
async fn sync(client: &reqwest::Client, url: &str) { let a = client.get(url).send().await; decide(1); let b = std::fs::read("x"); decide(2); }
async fn calm(client: &reqwest::Client, url: &str) { client.get(url).send().await; decide(3); shape(4); quiet(loud); settle(5).await; decide(6); }
async fn chatty(client: &reqwest::Client, url: &str) { client.get(url).send().await; decide(7); loud(url); decide(8); }`,
			[]string{"sync decide(2)", "chatty decide(8)", "through decide(10)"},
		},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			checkPingpong(t, tc.lang, tc.ext, tc.domain, tc.shell, nil, tc.want)
		})
	}
}

// A function may import a core module of a package; that is not I/O.
func TestSourcePingpongLocalCoreImport(t *testing.T) {
	files := fstest.MapFS{
		"pkg/domain.py": {Data: []byte("def decide(n): return n > 0")},
		"app.py":        {Data: []byte("from pkg.domain import decide\ndef run():\n    from pkg import domain\n    print(1); decide(1); domain.decide(2); decide(3)")},
	}
	got, err := Run(files, "python", []string{"pkg/domain.py"}, []string{"app.py"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if problems := strings.Join(got.Problems, "\n"); strings.Contains(problems, "\tpingpong ") {
		t.Errorf("want no pingpong site:\n%s", problems)
	}
}

// checkPingpong runs the gate on one domain file and one shell file, and
// checks that it reports exactly the calls in want, each as "function call".
func checkPingpong(t *testing.T, lang, ext, domain, shell string, allow, want []string) {
	t.Helper()
	domainFile, app := "domain."+ext, "app."+ext
	files := fstest.MapFS{domainFile: {Data: []byte(domain)}, app: {Data: []byte(shell)}}
	got, err := Run(files, lang, []string{domainFile}, []string{app}, allow, nil)
	if err != nil {
		t.Fatal(err)
	}
	problems := strings.Join(got.Problems, "\n")
	for _, w := range want {
		decl, expr, _ := strings.Cut(w, " ")
		if key := core.NewKey(app, decl, expr, core.KindPingpong).String(); !strings.Contains(problems, key) {
			t.Errorf("missing %s", key)
		}
	}
	if n := strings.Count(problems, "\tpingpong "); n != len(want) {
		t.Errorf("got %d pingpong sites, want %d:\n%s", n, len(want), problems)
	}
}
