# SoccerCast

축구 입중계 방송용 프로그램입니다. 라인업, 점수판, 골·카드·교체 알림, 승부 예측을 OBS 방송 화면에 띄웁니다.

## 받기

[최신 버전](../../releases/latest)에서 `SoccerCast.exe`를 받아 실행하세요. 설치는 필요 없습니다. (Windows 64비트, 크롬이나 엣지 필요)

- `SoccerCast.exe`: 방송용
- `SoccerCast-Manager.exe`: 다른 집에 있는 매니저가 골, 득점자, 카드, 교체를 대신 띄우는 프로그램. 방송인에게 받은 초대 코드로 연결합니다
- `SoccerCast-Dev.exe`: 지난 경기 다시보기로 골 알림을 시험하는 버전

켤 때 새 버전이 있으면 스스로 업데이트합니다. 설정에서 끌 수 있습니다. 켜 둔 동안에는 알림의 '지금 업데이트'를 누르면 끄지 않고 바뀝니다.

## 쓰는 법

- [사용 설명서](docs/사용%20설명서.pdf)
- [OBS 설정](docs/OBS%20설정.pdf)
- [투컴 설명서](docs/투컴%20설명서.pdf)
- [매니저 설명서](docs/매니저%20설명서.pdf)

## 알아두기

- 프리미어리그와 라리가 일정은 퍼블릭 도메인 자료인 [openfootball](https://github.com/openfootball/football.json)에서 받습니다. 챔피언스리그 일정과 라리가의 확정 시각은 이 저장소의 `web/cl.json`, `web/times.json`에서 받습니다. 두 파일을 고쳐 `main`에 올리면 새 버전 없이도 프로그램에 반영됩니다.
- 라인업과 득점자는 [API-Football](https://www.api-football.com/)에서 받습니다. 키는 각자 발급받아 프로그램에 넣습니다. 키는 그 컴퓨터에만 저장되고 이 저장소에는 없습니다.
- 골은 보고 있는 중계 창의 점수 숫자를 읽어 알립니다. 캡처한 화면은 저장하거나 보내지 않습니다.
- 매니저 연결은 켰을 때만 동작합니다. 두 프로그램은 무료 공개 MQTT 서버(broker.emqx.io, broker.hivemq.com)를 거쳐 이어지고, 내용은 초대 코드에서 만든 열쇠로 암호화(AES-256-GCM)합니다. 무료 서버라 항상 된다는 보장은 없습니다.
- 팀 로고와 경기 데이터의 권리는 각 권리자에게 있습니다.

## 악성 코드 점검

1.2.0을 Microsoft Defender와 ClamAV로 검사하고 실제로 켜서 관찰했습니다. [점검 보고서 보기](docs/보안점검/README.md)

## 문의

<details><summary>문의는 디스코드 아이디 (눌러서 보기)</summary>

`sugarvine0118`

</details>

## 새 버전 내기

`VERSION`의 번호를 올려 `main`에 올리면 시험을 거쳐 릴리스가 만들어지고, 프로그램이 다음에 켜질 때 받아 갑니다.
