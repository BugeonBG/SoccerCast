package main

import "testing"

func TestTeamNames(t *testing.T) {
	m := *teamNames.Load()
	s := &Schedule{lg: leagues[2]}
	s.ready(2026)
	en := map[string]bool{"Arsenal": true, "Aston Villa": true, "Liverpool": true, "Manchester City": true, "Manchester United": true}
	for _, x := range s.Matches {
		for _, n := range []string{eplName(x.Team1), eplName(x.Team2)} {
			if !en[n] && len(m[n]) < 20 {
				t.Error("이름 목록 없음", n, len(m[n]))
			}
		}
	}
	for k := range m {
		if eplName(k) != k || teamDict[k] == "" {
			t.Error("팀 이름이 다르다", k)
		}
	}
	for _, x := range [][3]string{
		{"Inter", "Lautaro Martínez", "라우타로"}, {"Inter", "L. Martínez", "라우타로"}, {"Inter", "Josep Martínez", "마르티네스"}, {"Manchester United", "L. Martinez", "리산드로"},
		{"FC Porto", "Diogo Costa", "디오구 코스타"}, {"FC Porto", "A. Costa", "알베르투"}, {"FC Porto", "André Silva", "안드레 실바"}, {"FC Porto", "In-Beom Hwang", "황인범"},
		{"Atletico Madrid", "Lee Kang-In", "이강인"}, {"Atletico Madrid", "Kang-in Lee", "이강인"}, {"Bayern München", "Kim Min-Jae", "김민재"}, {"Bayern Munich", "Min-Jae Kim", "김민재"},
		{"Real Madrid", "Vinícius Júnior", "비니시우스"}, {"Real Madrid", "Trent Alexander-Arnold", "아놀드"}, {"Real Madrid", "Brahim Díaz", "브라힘"}, {"Real Madrid", "José Mourinho", "모리뉴"},
		{"Barcelona", "Eric García", "에릭 가르시아"}, {"Barcelona", "Joan García", "주안 가르시아"}, {"Slavia Praha", "O. Kolář", "콜라르"}, {"Slavia Praha", "Tomáš Holeš", "홀레시"},
		{"Fenerbahçe", "İsmail Yüksek", "윅세크"}, {"Galatasaray", "Barış Alper Yılmaz", "바르슈"}, {"Feyenoord", "J. St. Juste", "신트위스터"}, {"PSV Eindhoven", "Mauro Júnior", "마우루"},
		{"Slavia Praha", "A. N&apos;Guessan", "은게상"}, {"Paris Saint Germain", "Khvicha Kvaratskhelia", "흐비차"}, {"Villarreal", "Luiz Júnior", "루이스 주니오르"}, {"Viking", "Kristoffer Haugen", "K. 헤우겐"},
		{"Arsenal", "Declan Rice", "라이스"}, {"", "Declan Rice", "라이스"}, {"Lens", "모르는 Nobody", "모르는 Nobody"}, {"Bayern München", "Hiroki Itō", "이토"},
	} {
		if g := (&Names{}).playerIn(x[0], 0, x[1]); g != x[2] {
			t.Error(x, g)
		}
	}
}
