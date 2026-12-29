package main

import (
	"math"
	"strconv"
	"strings"
)

type TeamName struct {
	Name  string `json:"name"`
	Short string `json:"short"`
	Color string `json:"color"`
}

// Names 는 사용자가 고친 한글 이름을 기억한다.
type Names struct {
	Teams   map[string]TeamName `json:"teams"`
	Players map[string]string   `json:"players"`
	Kits    map[string]KitSet   `json:"kits,omitempty"` // 사용자가 고친 유니폼
}

func (n *Names) team(id int, orig string) TeamName {
	if t, ok := n.Teams[strconv.Itoa(id)]; ok {
		return t
	}
	key := orig
	if _, ok := teamDict[orig]; !ok {
		if k, ok := nameIndex[foldName(orig)]; ok { // 자료마다 조금씩 다르게 적는다
			key = k
		}
	}
	if t, ok := teamDict[key]; ok {
		p := strings.Split(t, "|")
		r := TeamName{Name: p[0], Short: p[0]}
		if len(p) > 1 {
			r.Short = p[1]
		}
		return r
	}
	short := orig
	if r := []rune(orig); len(r) > 10 {
		short = strings.TrimSpace(string(r[:10]))
	}
	return TeamName{Name: orig, Short: short}
}

func (n *Names) player(id int, orig string) string { return n.playerIn("", id, orig) }

func (n *Names) playerIn(team string, id int, orig string) string {
	if v, ok := n.Players[strconv.Itoa(id)]; ok && id != 0 && v != "" {
		return v
	}
	v, _ := koreanIn(team, orig)
	return v
}

func rgb(h string) (r, g, b float64) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(h, "#"), 16, 32)
	return float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)
}

func tooClose(a, b string) bool {
	r1, g1, b1 := rgb(a)
	r2, g2, b2 := rgb(b)
	return math.Sqrt((r1-r2)*(r1-r2)+(g1-g2)*(g1-g2)+(b1-b2)*(b1-b2)) < 90
}

func alternate(home string) string {
	for _, c := range []string{"#F2F2F2", "#1B1F3B", "#C4262E"} {
		if !tooClose(home, c) {
			return c
		}
	}
	return "#F2F2F2"
}

func leagueName(id int, orig string) string {
	if n, ok := leagueDict[id]; ok {
		return n
	}
	return orig
}

var leagueDict = map[int]string{
	1: "월드컵", 2: "UEFA 챔피언스리그", 3: "UEFA 유로파리그", 848: "UEFA 콘퍼런스리그", 4: "유로", 5: "UEFA 네이션스리그",
	7: "아시안컵", 9: "코파 아메리카", 10: "국가대표 친선경기", 15: "FIFA 클럽 월드컵", 17: "AFC 챔피언스리그",
	39: "프리미어리그", 40: "챔피언십", 45: "FA컵", 48: "카라바오컵", 61: "리그 1", 78: "분데스리가", 81: "DFB 포칼",
	88: "에레디비시", 94: "프리메이라리가", 135: "세리에 A", 137: "코파 이탈리아", 140: "라리가", 143: "코파 델 레이",
	253: "MLS", 292: "K리그1", 293: "K리그2", 98: "J1리그", 307: "사우디 프로리그",
}

// "정식 이름|점수판 약칭"
var teamDict = map[string]string{
	// 프리미어리그
	"Arsenal": "아스널", "Aston Villa": "애스턴 빌라|빌라", "Bournemouth": "본머스", "Brentford": "브렌트퍼드", "Brighton": "브라이턴",
	"Burnley": "번리", "Chelsea": "첼시", "Crystal Palace": "크리스탈 팰리스|팰리스", "Everton": "에버턴", "Fulham": "풀럼",
	"Ipswich": "입스위치", "Leeds": "리즈", "Leicester": "레스터", "Liverpool": "리버풀", "Luton": "루턴",
	"Manchester City": "맨체스터 시티|맨시티", "Manchester United": "맨체스터 유나이티드|맨유", "Newcastle": "뉴캐슬",
	"Nottingham Forest": "노팅엄 포레스트|노팅엄", "Sheffield Utd": "셰필드 유나이티드|셰필드", "Southampton": "사우샘프턴",
	"Sunderland": "선덜랜드", "Tottenham": "토트넘", "West Ham": "웨스트햄", "Wolves": "울버햄프턴|울버햄튼",
	"Coventry": "코번트리", "Middlesbrough": "미들즈브러", "Hull City": "헐시티", "Swansea": "스완지", "Birmingham": "버밍엄", "Stoke City": "스토크",
	// 라리가
	"Real Madrid": "레알 마드리드|레알", "Barcelona": "바르셀로나|바르사", "Atletico Madrid": "아틀레티코 마드리드|아틀레티코",
	"Athletic Club": "아틀레틱 클루브|빌바오", "Real Sociedad": "레알 소시에다드|소시에다드", "Real Betis": "레알 베티스|베티스",
	"Villarreal": "비야레알", "Valencia": "발렌시아", "Sevilla": "세비야", "Girona": "지로나", "Osasuna": "오사수나", "Mallorca": "마요르카",
	"Celta Vigo": "셀타 비고|셀타", "Rayo Vallecano": "라요 바예카노|라요", "Getafe": "헤타페", "Espanyol": "에스파뇰", "Alaves": "알라베스",
	"Malaga": "말라가", "Racing Santander": "라싱 산탄데르|라싱", "Deportivo La Coruna": "데포르티보 라코루냐|데포르티보", "Almeria": "알메리아", "Granada CF": "그라나다", "Cadiz": "카디스",
	"Elche": "엘체", "Levante": "레반테", "Oviedo": "오비에도", "Las Palmas": "라스팔마스", "Leganes": "레가네스", "Valladolid": "바야돌리드",
	// 분데스리가
	"Bayern München": "바이에른 뮌헨|뮌헨", "Bayern Munich": "바이에른 뮌헨|뮌헨", "Borussia Dortmund": "도르트문트", "Bayer Leverkusen": "레버쿠젠",
	"RB Leipzig": "라이프치히", "VfB Stuttgart": "슈투트가르트", "Eintracht Frankfurt": "프랑크푸르트", "VfL Wolfsburg": "볼프스부르크",
	"Borussia Mönchengladbach": "묀헨글라트바흐|묀헨글", "SC Freiburg": "프라이부르크", "Union Berlin": "우니온 베를린|우니온",
	"FSV Mainz 05": "마인츠", "1899 Hoffenheim": "호펜하임", "FC Augsburg": "아우크스부르크", "Werder Bremen": "브레멘",
	"1. FC Heidenheim": "하이덴하임", "FC St. Pauli": "장크트파울리", "Hamburger SV": "함부르크", "1. FC Köln": "쾰른",
	// 세리에 A
	"Juventus": "유벤투스", "Inter": "인테르", "AC Milan": "AC 밀란|밀란", "Napoli": "나폴리", "AS Roma": "AS 로마|로마", "Lazio": "라치오",
	"Atalanta": "아탈란타", "Fiorentina": "피오렌티나", "Bologna": "볼로냐", "Torino": "토리노", "Udinese": "우디네세", "Genoa": "제노아",
	"Como": "코모", "Parma": "파르마", "Cagliari": "칼리아리", "Verona": "베로나", "Lecce": "레체", "Sassuolo": "사수올로", "Pisa": "피사", "Cremonese": "크레모네세",
	// 리그 1
	"Paris Saint Germain": "파리 생제르맹|PSG", "Marseille": "마르세유", "Monaco": "모나코", "Lyon": "리옹", "Lille": "릴", "Nice": "니스",
	"Lens": "랑스", "Rennes": "렌", "Strasbourg": "스트라스부르", "Toulouse": "툴루즈", "Nantes": "낭트", "Brest": "브레스트", "Angers": "앙제",
	"Auxerre": "오세르", "LE Havre": "르아브르", "Le Havre": "르아브르", "Metz": "메스", "Lorient": "로리앙", "Paris FC": "파리 FC",
	// 그 밖의 유럽
	"Ajax": "아약스", "PSV Eindhoven": "PSV 에인트호번|PSV", "Feyenoord": "페예노르트", "Benfica": "벤피카", "FC Porto": "포르투", "Sporting CP": "스포르팅",
	"Celtic": "셀틱", "Rangers": "레인저스", "Galatasaray": "갈라타사라이", "Fenerbahçe": "페네르바체", "Besiktas": "베식타시",
	"Club Brugge KV": "클뤼프 브뤼허|브뤼허", "Olympiakos Piraeus": "올림피아코스", "Crvena Zvezda": "츠르베나 즈베즈다|즈베즈다", "FK Crvena Zvezda": "츠르베나 즈베즈다|즈베즈다",
	"FC Midtjylland": "미트윌란", "Shakhtar Donetsk": "샤흐타르 도네츠크|샤흐타르", "Slavia Praha": "슬라비아 프라하|슬라비아", "Slovan Bratislava": "슬로반 브라티슬라바|슬로반", "AEK Athens FC": "AEK 아테네|AEK",
	"Bodo/Glimt": "보되/글림트|보되", "Viking": "바이킹", "LASK Linz": "LASK 린츠|LASK", "Lask Linz": "LASK 린츠|LASK", "Sabah FA": "사바흐",
	// K리그
	"Ulsan Hyundai FC": "울산 HD|울산", "Ulsan HD FC": "울산 HD|울산", "Jeonbuk Motors": "전북 현대|전북", "Pohang Steelers": "포항 스틸러스|포항",
	"FC Seoul": "FC 서울|서울", "Suwon Bluewings": "수원 삼성|수원", "Suwon City FC": "수원FC", "Gwangju FC": "광주FC|광주", "Daegu FC": "대구FC|대구",
	"Incheon United": "인천 유나이티드|인천", "Daejeon Citizen": "대전 하나 시티즌|대전", "Gangwon FC": "강원FC|강원", "Jeju United FC": "제주 SK|제주",
	"Gimcheon Sangmu FC": "김천 상무|김천", "FC Anyang": "FC 안양|안양", "Bucheon FC 1995": "부천FC|부천", "Seoul E-Land FC": "서울 이랜드|이랜드",
	"Busan I Park": "부산 아이파크|부산", "Jeonnam Dragons": "전남 드래곤즈|전남", "Seongnam FC": "성남FC|성남", "Gyeongnam FC": "경남FC|경남",
	// 국가대표
	"South Korea": "대한민국", "Korea Republic": "대한민국", "Japan": "일본", "China": "중국", "Australia": "호주", "Iran": "이란", "Saudi Arabia": "사우디아라비아|사우디",
	"Qatar": "카타르", "Iraq": "이라크", "Jordan": "요르단", "Uzbekistan": "우즈베키스탄|우즈벡", "United Arab Emirates": "아랍에미리트|UAE", "Oman": "오만", "Kuwait": "쿠웨이트",
	"Palestine": "팔레스타인", "Thailand": "태국", "Vietnam": "베트남", "Indonesia": "인도네시아", "Malaysia": "말레이시아", "Singapore": "싱가포르",
	"Brazil": "브라질", "Argentina": "아르헨티나", "Uruguay": "우루과이", "Colombia": "콜롬비아", "Paraguay": "파라과이", "Ecuador": "에콰도르", "Chile": "칠레", "Peru": "페루", "Bolivia": "볼리비아",
	"England": "잉글랜드", "France": "프랑스", "Spain": "스페인", "Germany": "독일", "Italy": "이탈리아", "Portugal": "포르투갈", "Netherlands": "네덜란드", "Belgium": "벨기에",
	"Croatia": "크로아티아", "Switzerland": "스위스", "Denmark": "덴마크", "Sweden": "스웨덴", "Norway": "노르웨이", "Poland": "폴란드", "Austria": "오스트리아", "Serbia": "세르비아",
	"Türkiye": "튀르키예", "Turkey": "튀르키예", "Ukraine": "우크라이나", "Wales": "웨일스", "Scotland": "스코틀랜드", "Czech Republic": "체코", "Czechia": "체코", "Hungary": "헝가리", "Greece": "그리스",
	"USA": "미국", "Mexico": "멕시코", "Canada": "캐나다", "Costa Rica": "코스타리카", "Panama": "파나마", "Jamaica": "자메이카",
	"Morocco": "모로코", "Senegal": "세네갈", "Nigeria": "나이지리아", "Ghana": "가나", "Cameroon": "카메룬", "Egypt": "이집트", "Algeria": "알제리", "Tunisia": "튀니지",
	"Ivory Coast": "코트디부아르", "South Africa": "남아프리카공화국|남아공", "New Zealand": "뉴질랜드",
	// 기타
	"Inter Miami": "인터 마이애미|마이애미", "Los Angeles FC": "LAFC", "Al-Nassr": "알나스르", "Al-Hilal Saudi FC": "알힐랄", "Al-Ittihad FC": "알이티하드",
}
