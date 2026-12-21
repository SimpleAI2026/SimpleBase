import sys,os,re,collections
root,exts,win=sys.argv[1],tuple(sys.argv[2].split(',')),int(sys.argv[3])
skip=('_test.go','.d.ts')
def norm(l):
    l=l.strip()
    return None if (not l or l.startswith('//') or l.startswith('/*') or l.startswith('*') or l in ('}','{',')','});','})')) else re.sub(r'\s+',' ',l)
idx=collections.defaultdict(list); lines={}
for dp,dn,fs in os.walk(root):
    dn[:]=[d for d in dn if d not in('node_modules','testdata','dist','locales','test')]
    for f in fs:
        if not f.endswith(exts) or f.endswith(skip): continue
        p=os.path.join(dp,f)
        if '/components/ui/' in p: continue
        ls=[norm(x) for x in open(p,encoding='utf-8',errors='ignore').read().split('\n')]
        ls=[(i+1,x) for i,x in enumerate(ls) if x]
        lines[p]=ls
        for i in range(len(ls)-win+1):
            key=tuple(x for _,x in ls[i:i+win])
            idx[key].append((p,ls[i][0]))
covered=set(); groups=0
for key,occ in idx.items():
    files={o for o in occ}
    if len(occ)>1 and len({p for p,_ in occ})>=1:
        groups+=1
        # count duplicate lines beyond first occurrence
        for p,ln in occ[1:]:
            for k in range(win): covered.add((p,ln,k))
# approximate: duplicated windows beyond first occurrence -> unique (file,startline)
dup_windows=sum(len(o)-1 for o in idx.values() if len(o)>1)
print(f"{root}: window={win} duplicated-window-groups={groups} extra-occurrences={dup_windows}")
top=sorted(((len(o),k[0],o[0]) for k,o in idx.items() if len(o)>1),reverse=True)[:6]
for n,first,loc in top: print(f"  x{n} {loc[0].replace(root+'/','')}:{loc[1]}  «{first[:70]}»")
