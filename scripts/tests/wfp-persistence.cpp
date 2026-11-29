// Windows SDK WFP persistence fixture. NOT a production kill switch.
// Only blocks TCP/UDP to loopback on one fixed high port. Never changes firewall
// defaults, other providers, the physical adapter or a real network destination.
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <windows.h>
#include <initguid.h>
#include <fwpmu.h>
#include <cstdio>
#include <cstring>
#pragma comment(lib, "fwpuclnt.lib")

static const GUID sub = {0xd0986b51,0x7462,0x4a75,{0x9a,0x37,0x73,0x58,0x50,0x11,0x18,0x01}};
static const GUID rules[2] = {
 {0xd0986b51,0x7462,0x4a75,{0x9a,0x37,0x73,0x58,0x50,0x11,0x18,0x02}},
 {0xd0986b51,0x7462,0x4a75,{0x9a,0x37,0x73,0x58,0x50,0x11,0x18,0x03}}
};
static constexpr UINT16 port = 51993;
static wchar_t subName[] = L"NEXUS WFP persistence fixture";
static wchar_t ruleName[] = L"NEXUS WFP fixture loopback only";

static DWORD inspect(HANDLE engine, int &count) {
 count=0;
 for(const auto &id: rules) {
  FWPM_FILTER0 *f=nullptr;
  DWORD e=FwpmFilterGetByKey0(engine,&id,&f);
  if(e==FWP_E_FILTER_NOT_FOUND) continue;
  if(e!=ERROR_SUCCESS) return e;
  bool own=f && IsEqualGUID(f->subLayerKey,sub) && (f->flags&FWPM_FILTER_FLAG_PERSISTENT) && f->action.type==FWP_ACTION_BLOCK;
  FwpmFreeMemory0(reinterpret_cast<void**>(&f));
  if(!own) return ERROR_INVALID_DATA;
  ++count;
 }
 return ERROR_SUCCESS;
}
static DWORD arm(HANDLE engine) {
 DWORD e=FwpmTransactionBegin0(engine,0);
 if(e) return e;
 FWPM_SUBLAYER0 sl{};
 sl.subLayerKey=sub;sl.displayData.name=subName;
 sl.flags=FWPM_SUBLAYER_FLAG_PERSISTENT;sl.weight=0x7f00;
 e=FwpmSubLayerAdd0(engine,&sl,nullptr);
 for(int i=0;!e && i<2;++i) {
  FWPM_FILTER_CONDITION0 conditions[2]{};
  conditions[0].fieldKey=FWPM_CONDITION_IP_REMOTE_ADDRESS;
  conditions[0].matchType=FWP_MATCH_EQUAL;
  FWP_BYTE_ARRAY16 v6{};v6.byteArray16[15]=1;
  if(i==0) {
   conditions[0].conditionValue.type=FWP_UINT32;
   conditions[0].conditionValue.uint32=0x7f000001;
  } else {
   conditions[0].conditionValue.type=FWP_BYTE_ARRAY16_TYPE;
   conditions[0].conditionValue.byteArray16=&v6;
  }
  conditions[1].fieldKey=FWPM_CONDITION_IP_REMOTE_PORT;
  conditions[1].matchType=FWP_MATCH_EQUAL;
  conditions[1].conditionValue.type=FWP_UINT16;
  conditions[1].conditionValue.uint16=port;
  FWPM_FILTER0 f{};
  f.filterKey=rules[i];f.displayData.name=ruleName;
  f.flags=FWPM_FILTER_FLAG_PERSISTENT;
  f.layerKey=i==0?FWPM_LAYER_ALE_AUTH_CONNECT_V4:FWPM_LAYER_ALE_AUTH_CONNECT_V6;
  f.subLayerKey=sub;f.weight.type=FWP_UINT8;f.weight.uint8=15;
  f.numFilterConditions=2;f.filterCondition=conditions;
  f.action.type=FWP_ACTION_BLOCK;
  e=FwpmFilterAdd0(engine,&f,nullptr,nullptr);
 }
 if(e) { FwpmTransactionAbort0(engine);return e; }
 e=FwpmTransactionCommit0(engine);
 if(e) FwpmTransactionAbort0(engine);
 return e;
}
static DWORD clear(HANDLE engine) {
 DWORD e=FwpmTransactionBegin0(engine,0);if(e)return e;
 for(const auto &id:rules) {
  e=FwpmFilterDeleteByKey0(engine,&id);
  if(e==FWP_E_FILTER_NOT_FOUND)e=0;
  if(e)break;
 }
 if(!e) {
  e=FwpmSubLayerDeleteByKey0(engine,&sub);
  if(e==FWP_E_SUBLAYER_NOT_FOUND)e=0;
 }
 if(e){FwpmTransactionAbort0(engine);return e;}
 e=FwpmTransactionCommit0(engine);
 if(e)FwpmTransactionAbort0(engine);
 return e;
}
int main(int argc,char **argv) {
 if(argc!=2)return 2;
 const bool install=std::strcmp(argv[1],"arm-hold")==0;
 const bool status=std::strcmp(argv[1],"status")==0;
 const bool remove=std::strcmp(argv[1],"clear")==0;
 if(!install&&!status&&!remove)return 2;
 HANDLE engine=nullptr;
 // Non-dynamic session. Persistent filters outlive its process.
 DWORD e=FwpmEngineOpen0(nullptr,RPC_C_AUTHN_WINNT,nullptr,nullptr,&engine);
 if(e){std::fprintf(stderr,"WFP open: %lu\n",e);return 1;}
 int count=0;
 if(install) {
  e=inspect(engine,count);
  if(!e && count!=0)e=ERROR_ALREADY_EXISTS;
  if(!e)e=arm(engine);
 }else if(remove){
  e=inspect(engine,count);
  if(!e)e=clear(engine);
 }else e=inspect(engine,count);
 FwpmEngineClose0(engine);
 if(e){std::fprintf(stderr,"WFP error: %lu\n",e);return 1;}
 if(status){std::printf("%d\n",count);return count==2?0:count==0?3:4;}
 if(install){
  std::puts("ARMED");std::fflush(stdout);
  Sleep(INFINITE); // fixture deliberately terminates this process
 }
 return 0;
}
