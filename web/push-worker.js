'use strict';
function pushPreferenceStore(mode,update){return new Promise((resolve,reject)=>{const open=indexedDB.open('richme-notification-preferences-v1',1);open.onupgradeneeded=()=>open.result.createObjectStore('preferences');open.onerror=()=>reject(open.error);open.onsuccess=()=>{const db=open.result,tx=db.transaction('preferences',mode),store=tx.objectStore('preferences');let value;const request=store.get('device');request.onsuccess=()=>{value=request.result;if(update){value=update(value);store.put(value,'device')}};tx.oncomplete=()=>{db.close();resolve(value)};tx.onerror=()=>{db.close();reject(tx.error)};tx.onabort=()=>{db.close();reject(tx.error)}}})}
function changePushPreferences(previous,message){
 const user=typeof message.user==='string'?message.user:'',book=/^[a-f0-9]{32}$/i.test(String(message.book||''))?message.book:'';
 if(!book)return {user:'',enabled:false,books:[],daily_books:[]};
 const same=previous?.user===user,books=new Set(same&&Array.isArray(previous.books)?previous.books:[]),daily=new Set(same&&Array.isArray(previous.daily_books)?previous.daily_books:[]);
 if(message.enabled===true){books.add(book);if(message.daily===true)daily.add(book);else if(message.daily===false)daily.delete(book)}else{books.delete(book);daily.delete(book)}
 return {user,enabled:books.size>0,books:[...books],daily_books:[...daily]};
}
function dailyPushDay(at=new Date()){return new Date(at.getTime()+8*3600000).toISOString().slice(0,10)}
self.addEventListener('message',event=>{if(event.data?.type!=='richme-push-device-state')return;event.waitUntil((event.data.read?pushPreferenceStore('readonly'):pushPreferenceStore('readwrite',previous=>changePushPreferences(previous,event.data))).then(async preferences=>{if(!event.data.read&&(event.data.enabled!==true||event.data.daily===false)){const existing=await self.registration.getNotifications();for(const notification of existing)if((!event.data.book||notification.data?.book===event.data.book)&&(event.data.enabled!==true||notification.data?.kind==='record'))notification.close()}event.ports[0]?.postMessage({ok:true,preferences})}).catch(()=>event.ports[0]?.postMessage({ok:false})))})
self.addEventListener('push',event=>{event.waitUntil((async()=>{
 let data;try{data=event.data?.json()}catch{return}
 if(!data||!/^[a-f0-9]{32}$/i.test(String(data.book))||!String(data.user||''))return;
 let preferences;try{preferences=await pushPreferenceStore('readonly')}catch{return}
 if(!preferences?.enabled||preferences.user!==data.user||!preferences.books?.includes(data.book))return;
 const record=data.kind==='record';if(record&&(!preferences.daily_books?.includes(data.book)||data.date!==dailyPushDay()))return;
 await self.registration.showNotification('RICHME',{body:data.test?'系统通知已连接，可以接收到期提醒。':record?'记下今天的收支吧，打开 RICHME 记一笔。':'有新的到期提醒，打开 RICHME 查看。',icon:'/assets/app/icon-192.png',badge:'/assets/app/icon-192.png',tag:'richme-'+data.book+(data.test?'-test':record?'-record-'+data.date:''),data:{book:data.book,...(record?{kind:'record'}:{})},renotify:false});
 })().catch(()=>{}))});
self.addEventListener('notificationclick',event=>{event.notification.close();event.waitUntil((async()=>{
 const book=String(event.notification.data?.book||'');if(!/^[a-f0-9]{32}$/i.test(book))return;
 const kind=event.notification.data?.kind==='record'?'record':'reminders',windows=await self.clients.matchAll({type:'window',includeUncontrolled:true}),client=windows.find(c=>{try{return new URL(c.url).origin===self.location.origin&&new URL(c.url).pathname==='/'}catch{return false}});
 if(client){client.postMessage({type:'richme-open-reminders',book,...(kind==='record'?{kind}:{})});await client.focus()}else await self.clients.openWindow('/?'+(kind==='record'?'record_book':'reminder_book')+'='+book);
 })())});
