import type {DirectoryEntry,Reminder} from './api'
import {directoryIndex} from './directories.ts'

export function reminderIndex(records:Reminder[]) {
  const entries:DirectoryEntry[]=['Upcoming','Unscheduled','Completed'].map(label=>({id:label,parent:'',label,kind:'directory',body:''}))
  for(const record of records) {
    const parent=record.completed?'Completed':record.due===null?'Unscheduled':'Upcoming'
    entries.push({id:record.id,parent,label:record.title,kind:'text',body:''})
  }
  return directoryIndex({revision:0,entries})
}

interface ReminderSchedule {
  due:number|null
  dateOnly?:string
}

export function reminderScheduleFields(schedule?:ReminderSchedule){
  if(schedule?.dateOnly)return {date:schedule.dateOnly,clock:''}
  if(schedule?.due==null)return {date:'',clock:''}
  const local=new Date(schedule.due*1000)
  const pad=(n:number)=>String(n).padStart(2,'0')
  return {
    date:[String(local.getFullYear()).padStart(4,'0'),pad(local.getMonth()+1),pad(local.getDate())].join('-'),
    clock:pad(local.getHours())+':'+pad(local.getMinutes())
  }
}

export function reminderSchedule(date:string,clock:string,previous?:ReminderSchedule):ReminderSchedule{
  if(!date)return {due:null}
  if(!clock)return {due:null,dateOnly:date}
  if(previous?.due!=null && !previous.dateOnly){
    const original=reminderScheduleFields(previous)
    // Unchanged controls must preserve the stored instant, even in an
    // ambiguous local hour or when an existing epoch includes seconds.
    if(original.date===date && original.clock===clock)return {due:previous.due}
  }
  return {due:new Date(date+'T'+clock).getTime()/1000}
}
