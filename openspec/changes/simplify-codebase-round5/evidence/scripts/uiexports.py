import re,sys,os,collections
root=sys.argv[1]
src=os.path.join(root,'src'); tests=os.path.join(root,'tests')
def files(d,exts):
    for dp,_,fs in os.walk(d):
        for f in fs:
            if f.endswith(exts): yield os.path.join(dp,f)
srcf=list(files(src,('.ts','.vue'))); testf=list(files(tests,('.ts',)))
text={f:open(f,encoding='utf-8').read() for f in srcf+testf}
alltext_src="\n".join(text[f] for f in srcf)
alltext_test="\n".join(text[f] for f in testf)
exp_re=re.compile(r'^export\s+(?:async\s+)?(?:function|const|let|class|interface|type|enum)\s+([A-Za-z0-9_$]+)',re.M)
res=[]
for f in srcf:
    if not f.endswith('.ts') or '/locales/' in f: continue
    for m in exp_re.finditer(text[f]):
        n=m.group(1)
        pat=re.compile(r'\b'+re.escape(n)+r'\b')
        other_src=sum(len(pat.findall(text[g])) for g in srcf if g!=f)
        own=len(pat.findall(text[f]))-1
        t=len(pat.findall(alltext_test))
        if other_src==0:
            res.append((n,f.replace(root+'/',''),own,t))
print("zero cross-file src refs:",len(res))
for n,f,own,t in sorted(res,key=lambda x:x[1]): print(f"{f}\t{n}\town={own}\ttests={t}")
