package dbviewer

import (
	"context"
	"fmt"
	"strings"
)

// RunMongoAdvisor reads index use and collection scan counters with a fixed script; it takes no caller input.
func (t Target) RunMongoAdvisor(ctx context.Context) (MongoResult, error) {
	// ref: 9b0bf396c2ea
	return t.RunMongo(ctx, MongoQuery{Op: MongoCollections, script: mongoAdvisorScript(t.Limits)})
}

func mongoAdvisorScript(lim Limits) string {
	var b strings.Builder
	b.WriteString(`(function(){try{`)
	b.WriteString(`if(process.env.MONGO_INITDB_ROOT_USERNAME){db.getSiblingDB("admin").auth(process.env.MONGO_INITDB_ROOT_USERNAME,process.env.MONGO_INITDB_ROOT_PASSWORD);}`)
	// One deadline for the whole script: LEFT is what remains for the next operation, LATE stops the loops.
	fmt.Fprintf(&b, `var END=Date.now()+%d,left=%d,cut=false;`, lim.Timeout.Milliseconds(), lim.SchemaRows)
	b.WriteString(`var LEFT=function(){return Math.max(1,END-Date.now());};var LATE=function(){if(Date.now()>=END){cut=true;}return cut;};`)
	b.WriteString(`var OUT=function(o){print(JSON.stringify(o));};var skip=function(c,e){OUT({kind:"not_checked",check:c,reason:String(e.message||e)});};`)
	b.WriteString(`db.getMongo().getDBs().databases.map(function(x){return x.name;}).filter(function(n){return n!=="admin"&&n!=="config"&&n!=="local";}).forEach(function(dn){if(LATE()){return;}`)
	b.WriteString(`var d=db.getSiblingDB(dn),cs;try{cs=d.getCollectionInfos({type:"collection"},true);}catch(e){skip("collections",e);return;}`)
	b.WriteString(`cs.forEach(function(ci){if(left<=0||ci.name.indexOf("system.")===0||LATE()){return;}left--;var c=d.getCollection(ci.name),ns=dn+"."+ci.name;`)
	b.WriteString(`try{var keep={_id_:1};c.getIndexes().forEach(function(x){if(x.unique||x.expireAfterSeconds!==undefined){keep[x.name]=1;}});`)
	b.WriteString(`c.aggregate([{$indexStats:{}}],{maxTimeMS:LEFT()}).toArray().forEach(function(s){if(!keep[s.name]&&Number(s.accesses.ops)===0){OUT({kind:"unused_index",ns:ns,index:s.name,since:s.accesses.since.toISOString()});}});}catch(e){skip("index use",e);}`)
	b.WriteString(`if(LATE()){return;}try{var n=0;c.aggregate([{$collStats:{queryExecStats:{}}}],{maxTimeMS:LEFT()}).toArray().forEach(function(x){n+=Number(x.queryExecStats.collectionScans.nonTailable);});`)
	b.WriteString(`if(n>0){OUT({kind:"collscan",ns:ns,scans:n,docs:Number(c.estimatedDocumentCount({maxTimeMS:LEFT()}))});}}catch(e){skip("collection scans",e);}`)
	b.WriteString(`});});if(left<=0||cut){print("` + mongoMoreMark + `");}`)
	b.WriteString(`print("` + mongoDoneMark + `");}catch(e){print("` + mongoErrPrefix + `"+String(e.message||e));}})()` + "\n")
	return b.String()
}
