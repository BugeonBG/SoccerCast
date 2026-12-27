# web/manual.html로 web/manual.pdf를 만든다. 사용법: python3 tools/manual/pdf.py
import os,threading,functools
from http.server import SimpleHTTPRequestHandler as H,ThreadingHTTPServer as T
from playwright.sync_api import sync_playwright
R=os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))));v=open(R+'/VERSION').read().strip()
class Q(H):
    def log_message(s,*a):pass
sv=T(('127.0.0.1',0),functools.partial(Q,directory=R+'/web'));threading.Thread(target=sv.serve_forever,daemon=True).start()
u=f'http://127.0.0.1:{sv.server_port}/manual'
with sync_playwright() as p:
    b=p.chromium.launch(executable_path='/usr/bin/google-chrome');g=b.new_page()
    html=open(R+'/web/manual.html').read().replace('<!--v-->',v+' 기준').replace('<!--dev-->','')
    g.route(u,lambda r:r.fulfill(body=html,content_type='text/html; charset=utf-8'));g.goto(u);g.evaluate('document.fonts.ready');g.wait_for_timeout(500)
    g.pdf(path=R+'/web/manual.pdf',prefer_css_page_size=True,print_background=True,outline=True,tagged=True,display_header_footer=True,header_template='<span></span>',footer_template='<div style="width:100%;text-align:center;font-size:8px;color:#6B5F4E"><span class="pageNumber"></span></div>');b.close()
