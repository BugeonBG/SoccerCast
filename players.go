package main

import (
	"html"
	"strings"
	"sync/atomic"
	"time"
)

var foldMap = strings.NewReplacer("ø", "o", "ö", "o", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ő", "o", "á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ă", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "ę", "e", "í", "i", "ì", "i", "î", "i", "ï", "i", "ı", "i", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ć", "c", "č", "c", "ñ", "n", "ń", "n", "š", "s", "ş", "s", "ś", "s", "ž", "z", "ż", "z", "ğ", "g", "ł", "l", "đ", "d", "ý", "y", "ß", "ss", "æ", "ae", ".", " ", "’", "'",
	"ř", "r", "ě", "e", "ė", "e", "ē", "e", "ů", "u", "ū", "u", "ű", "u", "ť", "t", "ţ", "t", "ț", "t", "ș", "s", "ď", "d", "ľ", "l", "ĺ", "l", "ň", "n", "ņ", "n", "ź", "z", "ō", "o", "ā", "a", "ą", "a", "ī", "i", "ð", "d", "þ", "th", "ə", "a", "\u0307", "", "\u0301", "", "\u0300", "", "\u0302", "", "\u0303", "", "\u0308", "", "\u030c", "", "\u0327", "", "\u030a", "")

// 새로 받을 수 있는 이름 목록(web/players.txt). 프로그램에 든 것보다 먼저 본다
var moreNames atomic.Pointer[map[string]string]

// 팀마다 따로 찾는 이름(web/players-cl.txt). 성이 같은 다른 팀 선수와 섞이지 않는다
var teamNames atomic.Pointer[map[string]map[string]string]

func init() {
	b, _ := webFS.ReadFile("web/players.txt")
	setNames(parseNames(b))
	dictBare = bareNames(playerDict)
	b, _ = webFS.ReadFile("web/players-cl.txt")
	t := parseTeamNames(b)
	teamNames.Store(&t)
}

// "[팀]" 아래에 "이름=한글" 을 쉼표나 줄로 나눠 적는다. 이름은 성만 적어도 되고, 한 팀에 성이 같은 선수가 있으면 "이름 첫 글자 + 성" 으로 적는다
func parseTeamNames(b []byte) map[string]map[string]string {
	out := map[string]map[string]string{}
	var m map[string]string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if n := len(l); n > 2 && l[0] == '[' && l[n-1] == ']' {
			m = map[string]string{}
			out[l[1:n-1]] = m
			continue
		}
		if m == nil || strings.HasPrefix(l, "#") {
			continue
		}
		for _, w := range strings.Split(l, ",") {
			k, v, ok := strings.Cut(strings.TrimSpace(w), "=")
			if v = clean(v, 30); ok && k != "" && v != "" {
				m[bare(k)] = v
			}
		}
	}
	return out
}

func nameParts(name string) []string {
	return strings.Fields(foldMap.Replace(strings.ToLower(html.UnescapeString(name)))) // 데이터가 O&apos;Reilly 로 보내기도 한다
}

// 그 팀의 이름 목록에서 먼저 찾는다. 이름 전체, 첫 글자 + 성, 뒤에서부터의 성, 낱말 하나 차례다
func koreanIn(team, name string) (string, bool) {
	m := (*teamNames.Load())[eplName(team)]
	p := nameParts(name)
	if n := len(p); m != nil && n > 0 {
		keys := []string{strings.Join(p, " ")}
		if n > 1 {
			f := string([]rune(p[0])[:1]) + " "
			keys = append(keys, f+strings.Join(p[1:], " "), f+p[n-1])
			for i := 1; i < n; i++ {
				keys = append(keys, strings.Join(p[i:], " "))
			}
			for i := n - 2; i >= 0; i-- {
				if len(p[i]) > 2 {
					keys = append(keys, p[i])
				}
			}
		}
		for _, k := range keys {
			if v, ok := m[bare(k)]; ok {
				return v, true
			}
		}
	}
	return korean(name)
}

var (
	moreBare atomic.Pointer[map[string]string]
	dictBare map[string]string
)

func setNames(m map[string]string) {
	b := bareNames(m)
	moreBare.Store(&b)
	moreNames.Store(&m)
}

func parseNames(b []byte) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if v = clean(v, 30); ok && !strings.HasPrefix(k, "#") && k != "" && v != "" {
			m[k] = v
		}
	}
	return m
}

// 따옴표와 붙임표가 있고 없고는 같은 이름으로 본다 (O'Reilly, OReilly / Ait-Nouri, Ait Nouri)
func bare(s string) string {
	return strings.Join(strings.Fields(bareMap.Replace(s)), " ")
}

var bareMap = strings.NewReplacer("'", "", "`", "", "´", "", "‘", "", "-", " ", "–", " ")

func bareNames(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		if n := bare(k); n != k {
			out[n] = v
		}
	}
	return out
}

// 한글 이름을 찾는다. "Declan Rice" 와 "D. Rice" 는 모두 "d rice" 로 찾고,
// "Emiliano Buendía Stati" 처럼 긴 이름은 첫 글자에 가운데나 끝 이름을 붙여서도 찾는다.
// "Mathis Rayan Cherki" 처럼 가운데 이름으로 불리는 선수도 찾는다
func korean(name string) (string, bool) {
	p := nameParts(name)
	if len(p) == 0 {
		return name, false
	}
	keys := []string{strings.Join(p, " ")}
	first := func(s string) string { return string([]rune(s)[:1]) + " " }
	if n := len(p); n > 1 {
		keys = append(keys, first(p[0])+strings.Join(p[1:], " "))
		if n > 2 {
			keys = append(keys, first(p[0])+p[n-1])
			for i := 1; i < n-1; i++ {
				keys = append(keys, first(p[0])+p[i])
			}
			for i := 1; i < n-1; i++ {
				keys = append(keys, first(p[i])+p[n-1])
			}
		}
	}
	more := *moreNames.Load()
	for _, k := range keys {
		if v, ok := more[k]; ok {
			return v, true
		}
		if v, ok := playerDict[k]; ok {
			return v, true
		}
	}
	for _, k := range keys {
		k = bare(k)
		for _, m := range []map[string]string{more, playerDict, *moreBare.Load(), dictBare} {
			if v, ok := m[k]; ok {
				return v, true
			}
		}
	}
	return name, false
}

// 이름 목록을 새로 받아 이미 나와 있는 라인업에도 넣는다. 사용자가 고친 이름은 건드리지 않는다
func (a *App) namesLoop() {
	set := func(b []byte) bool {
		m := parseNames(b)
		if len(m) < 100 { // 엉뚱한 것을 받았다
			return false
		}
		setNames(m)
		return true
	}
	own := ownBase()
	if a.eplURL != "" {
		own = a.eplURL
	}
	for {
		if own != "" {
			if b, err := getFile(own + "players.txt"); err == nil {
				set(b)
			}
			if b, err := getFile(own + "players-cl.txt"); err == nil {
				if t := parseTeamNames(b); len(t) >= 10 {
					teamNames.Store(&t)
				}
			}
		}
		if a.renameAll() {
			a.changed()
		}
		time.Sleep(20 * time.Minute)
	}
}

func (a *App) renameAll() bool {
	a.E.mu.Lock()
	defer a.E.mu.Unlock()
	m, hit := &a.E.M, false
	if m.Mode != "api" {
		return false
	}
	fix := func(team string, id int, name *string) {
		if n := a.Names.playerIn(team, id, *name); n != *name {
			*name, hit = n, true
		}
	}
	for i := range m.Teams {
		t := &m.Teams[i]
		for _, l := range [][]Player{t.XI, t.Bench} {
			for j := range l {
				if l[j].Name == l[j].Orig {
					fix(t.Orig, l[j].ID, &l[j].Name)
				}
			}
		}
		if n, ok := koreanIn(t.Orig, t.Coach); ok && n != t.Coach {
			t.Coach, hit = n, true
		}
	}
	for i := range m.Events {
		ev := &m.Events[i]
		for _, x := range []struct {
			id   int
			name *string
		}{{ev.PID, &ev.Player}, {ev.AID, &ev.Assist}} {
			if p := a.E.findPlayer(a.E.playerSide(*ev), x.id); p != nil && x.id != 0 {
				if *x.name != p.Name {
					*x.name, hit = p.Name, true
				}
			} else if *x.name != "" {
				fix(m.Teams[a.E.playerSide(*ev)].Orig, x.id, x.name)
			}
		}
	}
	return hit
}

// 자주 나오는 선수의 한글 이름. 여기 없으면 원래 이름 그대로 두고, 조작판에서 고친 이름이 항상 우선한다.
var playerDict = map[string]string{
	"g magalhaes":        "마갈량이스",
	"gabriel":            "마갈량이스",
	"c tzolis":           "촐리스",
	"a santos":           "산투스",
	"d raya":             "라야",
	"w saliba":           "살리바",
	"b white":            "벤 화이트",
	"j timber":           "팀버",
	"r calafiori":        "칼라피오리",
	"k arrizabalaga":     "케파",
	"m dowman":           "다우먼",
	"k darlow":           "달로",
	"r munro":            "먼로",
	"p hincapie":         "인카피에",
	"c mosquera":         "모스케라",
	"d rice":             "라이스",
	"m odegaard":         "외데고르",
	"m zubimendi":        "수비멘디",
	"m merino":           "메리노",
	"k havertz":          "하베르츠",
	"b saka":             "사카",
	"g martinelli":       "마르티넬리",
	"l trossard":         "트로사르",
	"n madueke":          "마두에케",
	"e eze":              "에제",
	"v gyokeres":         "요케레스",
	"g jesus":            "제주스",
	"e nwaneri":          "은와네리",
	"m lewis skelly":     "루이스스켈리",
	"m lewis-skelly":     "루이스스켈리",
	"c norgaard":         "뇌르고르",
	"e konsa":            "콘사",
	"b guimaraes":        "기마랑이스",
	"s lammens":          "라멘스",
	"a bayindir":         "바이은드르",
	"d dalot":            "달롯",
	"n mazraoui":         "마즈라위",
	"h maguire":          "매과이어",
	"m de ligt":          "더리흐트",
	"l shaw":             "쇼",
	"l yoro":             "요로",
	"p dorgu":            "도르구",
	"a heaven":           "헤븐",
	"k mainoo":           "마이누",
	"casemiro":           "카세미루",
	"b fernandes":        "브루노",
	"m ugarte":           "우가르테",
	"m mount":            "마운트",
	"b mbeumo":           "음뵈모",
	"m cunha":            "쿠냐",
	"a diallo":           "아마드",
	"b sesko":            "셰슈코",
	"j zirkzee":          "지르크지",
	"m rashford":         "래시포드",
	"s lacey":            "레이시",
	"a garnacho":         "가르나초",
	"r hojlund":          "호일룬",
	"a onana":            "오나나",
	"alisson":            "알리송",
	"a becker":           "알리송",
	"g mamardashvili":    "마마르다슈빌리",
	"v van dijk":         "판데이크",
	"i konate":           "코나테",
	"j gomez":            "고메즈",
	"a robertson":        "로버트슨",
	"m kerkez":           "케르케즈",
	"c bradley":          "브래들리",
	"j frimpong":         "프림퐁",
	"r gravenberch":      "흐라번베르흐",
	"a mac allister":     "맥알리스터",
	"d szoboszlai":       "소보슬라이",
	"c jones":            "존스",
	"w endo":             "엔도",
	"f wirtz":            "비르츠",
	"m salah":            "살라",
	"c gakpo":            "각포",
	"a isak":             "이사크",
	"h ekitike":          "에키티케",
	"f chiesa":           "키에사",
	"l diaz":             "디아스",
	"d nunez":            "누녜스",
	"t alexander-arnold": "아놀드",
	"g donnarumma":       "돈나룸마",
	"ederson":            "에데르송",
	"r dias":             "후벵 디아스",
	"j gvardiol":         "그바르디올",
	"j stones":           "스톤스",
	"n ake":              "아케",
	"r ait-nouri":        "아이트누리",
	"a khusanov":         "후사노프",
	"r lewis":            "루이스",
	"m nunes":            "누네스",
	"rodri":              "로드리",
	"b silva":            "베르나르두",
	"t reijnders":        "레인더르스",
	"n gonzalez":         "니코",
	"m kovacic":          "코바치치",
	"p foden":            "포든",
	"r cherki":           "셰르키",
	"j doku":             "도쿠",
	"o marmoush":         "마르무시",
	"savinho":            "사비뉴",
	"e haaland":          "홀란드",
	"k de bruyne":        "더브라위너",
	"j grealish":         "그릴리시",
	"m guehi":            "게히",
	"a semenyo":          "세메뇨",
	"r sanchez":          "산체스",
	"r james":            "제임스",
	"l colwill":          "콜윌",
	"w fofana":           "포파나",
	"t chalobah":         "찰로바",
	"m cucurella":        "쿠쿠레야",
	"m gusto":            "귀스토",
	"m caicedo":          "카이세도",
	"e fernandez":        "엔소",
	"r lavia":            "라비아",
	"c palmer":           "파머",
	"p neto":             "네투",
	"j pedro":            "주앙 페드루",
	"estevao":            "이스테방",
	"l delap":            "델랍",
	"j gittens":          "기튼스",
	"g vicario":          "비카리오",
	"p porro":            "포로",
	"c romero":           "로메로",
	"m van de ven":       "판더펜",
	"k danso":            "단소",
	"d udogie":           "우도기",
	"d spence":           "스펜스",
	"r bentancur":        "벤탄쿠르",
	"p m sarr":           "사르",
	"p sarr":             "사르",
	"j palhinha":         "팔리냐",
	"l bergvall":         "베리발",
	"a gray":             "그레이",
	"j maddison":         "매디슨",
	"d kulusevski":       "쿨루셉스키",
	"m kudus":            "쿠두스",
	"x simons":           "시몬스",
	"d solanke":          "솔란케",
	"richarlison":        "히샬리송",
	"b johnson":          "존슨",
	"m tel":              "텔",
	"r kolo muani":       "콜로무아니",
	"n pope":             "포프",
	"a ramsdale":         "램즈데일",
	"k trippier":         "트리피어",
	"t livramento":       "리브라멘토",
	"f schar":            "셰어",
	"s botman":           "보트만",
	"d burn":             "번",
	"m thiaw":            "티아우",
	"s tonali":           "토날리",
	"joelinton":          "조엘린톤",
	"a gordon":           "고든",
	"h barnes":           "반스",
	"j murphy":           "머피",
	"a elanga":           "엘랑가",
	"n woltemade":        "볼테마데",
	"y wissa":            "위사",
	"e martinez":         "마르티네스",
	"m cash":             "캐시",
	"p torres":           "파우 토레스",
	"l digne":            "디뉴",
	"b kamara":           "카마라",
	"y tielemans":        "틸레만스",
	"j mcginn":           "맥긴",
	"m rogers":           "로저스",
	"o watkins":          "왓킨스",
	"d malen":            "말런",
	"j sancho":           "산초",
	"j pickford":         "픽퍼드",
	"j tarkowski":        "타코우스키",
	"j branthwaite":      "브랜스웨이트",
	"i ndiaye":           "은디아예",
	"k dewsbury-hall":    "듀스버리홀",
	"d henderson":        "헨더슨",
	"d munoz":            "무뇨스",
	"a wharton":          "워튼",
	"j mateta":           "마테타",
	"j-p mateta":         "마테타",
	"i sarr":             "이스마일라 사르",
	"j bowen":            "보언",
	"l paqueta":          "파케타",
	"k mitoma":           "미토마",
	"d welbeck":          "웰벡",
	"m gibbs-white":      "깁스화이트",
	"c wood":             "우드",
	"m sels":             "셀스",
	"murillo":            "무릴루",
	"e anderson":         "앤더슨",
	"r jimenez":          "히메네스",
	"a iwobi":            "이워비",
	"h wilson":           "윌슨",
	"t courtois":         "쿠르투아",
	"e militao":          "밀리탕",
	"a rudiger":          "뤼디거",
	"d huijsen":          "하위선",
	"d carvajal":         "카르바할",
	"a carreras":         "카레라스",
	"f mendy":            "멘디",
	"a tchouameni":       "추아메니",
	"e camavinga":        "카마빙가",
	"f valverde":         "발베르데",
	"j bellingham":       "벨링엄",
	"a guler":            "귈러",
	"k mbappe":           "음바페",
	"rodrygo":            "호드리구",
	"v junior":           "비니시우스",
	"vinicius junior":    "비니시우스",
	"vini jr":            "비니시우스",
	"f mastantuono":      "마스탄투오노",
	"b diaz":             "브라힘",
	"m ter stegen":       "테어슈테겐",
	"j garcia":           "주안 가르시아",
	"w szczesny":         "슈쳉스니",
	"j kounde":           "쿤데",
	"p cubarsi":          "쿠바르시",
	"r araujo":           "아라우호",
	"a balde":            "발데",
	"pedri":              "페드리",
	"gavi":               "가비",
	"f de jong":          "더용",
	"d olmo":             "올모",
	"f lopez":            "페르민",
	"l yamal":            "야말",
	"raphinha":           "하피냐",
	"r lewandowski":      "레반도프스키",
	"f torres":           "페란",
	"j oblak":            "오블락",
	"j alvarez":          "알바레스",
	"a griezmann":        "그리즈만",
	"a sorloth":          "쇠를로트",
	"koke":               "코케",
	"m neuer":            "노이어",
	"d upamecano":        "우파메카노",
	"j tah":              "타",
	"a davies":           "데이비스",
	"j kimmich":          "키미히",
	"a pavlovic":         "파블로비치",
	"l goretzka":         "고레츠카",
	"j musiala":          "무시알라",
	"m olise":            "올리세",
	"s gnabry":           "그나브리",
	"h kane":             "케인",
	"n jackson":          "잭슨",
	"k laimer":           "라이머",
	"r guerreiro":        "게헤이루",
	"l chevalier":        "슈발리에",
	"a hakimi":           "하키미",
	"marquinhos":         "마르키뉴스",
	"w pacho":            "파초",
	"n mendes":           "누누 멘데스",
	"vitinha":            "비티냐",
	"j neves":            "주앙 네베스",
	"f ruiz":             "파비안",
	"o dembele":          "뎀벨레",
	"b barcola":          "바르콜라",
	"k kvaratskhelia":    "흐비차",
	"d doue":             "두에",
	"g ramos":            "하무스",
	"w zaire-emery":      "자이르에메리",
	"s mayulu":           "마율루",
	"y sommer":           "좀머",
	"a bastoni":          "바스토니",
	"n barella":          "바렐라",
	"h calhanoglu":       "찰하놀루",
	"m thuram":           "튀랑",
	"f dimarco":          "디마르코",
	"r leao":             "레앙",
	"c pulisic":          "풀리식",
	"l modric":           "모드리치",
	"s mctominay":        "맥토미니",
	"r lukaku":           "루카쿠",
	"p dybala":           "디발라",
	"c ronaldo":          "호날두",
	"l messi":            "메시",
	"neymar":             "네이마르",
	"son heung-min":      "손흥민",
	"h-m son":            "손흥민",
	"heung-min son":      "손흥민",
	"lee kang-in":        "이강인",
	"kang-in lee":        "이강인",
	"kim min-jae":        "김민재",
	"min-jae kim":        "김민재",
	"hwang hee-chan":     "황희찬",
	"hee-chan hwang":     "황희찬",
	"hwang in-beom":      "황인범",
	"in-beom hwang":      "황인범",
	"lee jae-sung":       "이재성",
	"jae-sung lee":       "이재성",
	"cho gue-sung":       "조규성",
	"gue-sung cho":       "조규성",
	"oh hyeon-gyu":       "오현규",
	"hyeon-gyu oh":       "오현규",
	"bae jun-ho":         "배준호",
	"jun-ho bae":         "배준호",
	"yang min-hyeok":     "양민혁",
	"min-hyeok yang":     "양민혁",
	"seol young-woo":     "설영우",
	"young-woo seol":     "설영우",
	"kim seung-gyu":      "김승규",
	"seung-gyu kim":      "김승규",
	"jo hyeon-woo":       "조현우",
	"hyeon-woo jo":       "조현우",
	"paik seung-ho":      "백승호",
	"seung-ho paik":      "백승호",
	"jens castrop":       "카스트로프",
	"j castrop":          "카스트로프",
}
