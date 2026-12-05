// NEXUS WFP policy candidate: common rule construction, transactional writes.
// NEXUS_GUARD builds the service helper. The fixture has separate object keys.
#define WIN32_LEAN_AND_MEAN
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <initguid.h>
#include <fwpmu.h>
#include <iphlpapi.h>
#include <cwchar>
#include <cstdlib>
#include <cstdio>
#include <cstring>
#include <vector>
#pragma comment(lib,"fwpuclnt.lib")
#pragma comment(lib,"ws2_32.lib")
namespace nexus {
#if defined(NEXUS_GUARD)
static const GUID sub={0x1d79c7a6,0xc336,0x4abc,{0x84,0x36,0xc0,0x49,0x20,0xb3,0xba,0x70}};
#else
static const GUID sub={0x4ab6c39d,0x24e6,0x481e,{0xa2,0x9f,0x38,0x27,0x11,0xac,0x4d,0x70}};
#endif
static wchar_t subName[]=L"NEXUS VPN outbound policy";
static wchar_t ruleName[]=L"NEXUS outbound rule";
static constexpr UINT16 endpointPort=51994, deniedPort=51995;
static GUID ruleKey(unsigned i){GUID g=sub;g.Data4[7]=static_cast<BYTE>(0x71+i);return g;}
static FWPM_FILTER_CONDITION0 port(UINT16 value){
 FWPM_FILTER_CONDITION0 c{};c.fieldKey=FWPM_CONDITION_IP_REMOTE_PORT;c.matchType=FWP_MATCH_EQUAL;c.conditionValue.type=FWP_UINT16;c.conditionValue.uint16=value;return c;
}
static FWPM_FILTER_CONDITION0 address(bool v6,FWP_BYTE_ARRAY16 &bytes,UINT32 v4){
 FWPM_FILTER_CONDITION0 c{};c.fieldKey=FWPM_CONDITION_IP_REMOTE_ADDRESS;c.matchType=FWP_MATCH_EQUAL;
 if(v6){c.conditionValue.type=FWP_BYTE_ARRAY16_TYPE;c.conditionValue.byteArray16=&bytes;}
 else{c.conditionValue.type=FWP_UINT32;c.conditionValue.uint32=v4;}
 return c;
}
static FWPM_FILTER_CONDITION0 app(FWP_BYTE_BLOB *id){
 FWPM_FILTER_CONDITION0 c{};c.fieldKey=FWPM_CONDITION_ALE_APP_ID;c.matchType=FWP_MATCH_EQUAL;c.conditionValue.type=FWP_BYTE_BLOB_TYPE;c.conditionValue.byteBlob=id;return c;
}
static FWPM_FILTER_CONDITION0 iface(UINT64 &luid){
 FWPM_FILTER_CONDITION0 c{};c.fieldKey=FWPM_CONDITION_IP_LOCAL_INTERFACE;c.matchType=FWP_MATCH_EQUAL;c.conditionValue.type=FWP_UINT64;c.conditionValue.uint64=&luid;return c;
}
static FWPM_FILTER_CONDITION0 loopback(){
 FWPM_FILTER_CONDITION0 c{};c.fieldKey=FWPM_CONDITION_FLAGS;c.matchType=FWP_MATCH_FLAGS_ALL_SET;c.conditionValue.type=FWP_UINT32;c.conditionValue.uint32=FWP_CONDITION_FLAG_IS_LOOPBACK;return c;
}
static DWORD add(HANDLE engine,unsigned index,bool v6,bool allow,std::vector<FWPM_FILTER_CONDITION0> cond){
 FWPM_FILTER0 f{};f.filterKey=ruleKey(index);f.displayData.name=ruleName;
 f.layerKey=v6?FWPM_LAYER_ALE_AUTH_CONNECT_V6:FWPM_LAYER_ALE_AUTH_CONNECT_V4;
 f.subLayerKey=sub;f.flags=FWPM_FILTER_FLAG_PERSISTENT;
 // Higher-weight exact permits win inside this sublayer. Keep permits soft
 // so they cannot override other providers' blocks. Denials are hard.
 if(!allow)f.flags|=FWPM_FILTER_FLAG_CLEAR_ACTION_RIGHT;
 f.weight.type=FWP_UINT8;f.weight.uint8=allow?15:0;
 f.action.type=allow?FWP_ACTION_PERMIT:FWP_ACTION_BLOCK;
 f.numFilterConditions=static_cast<UINT32>(cond.size());f.filterCondition=cond.empty()?nullptr:cond.data();
 return FwpmFilterAdd0(engine,&f,nullptr,nullptr);
}
// Production ALE rule planner used by the experimental protected IPC operation.
// It needs an independent packet-level policy, service integration, strict
// endpoint resolution, network bootstrap and recovery tests before deployment.
// The chosen endpoint is a numeric IP and one transport port, appId comes from
// the checksum-verified engine executable; no generic application exemption.
[[maybe_unused]] static DWORD installProductionALE(HANDLE engine,bool endpointV6,
 FWP_BYTE_ARRAY16 &endpoint6,UINT32 endpoint4,UINT16 endpoint,UINT8 protocol,FWP_BYTE_BLOB *appId,UINT64 *tunLuid){
 if(!appId||!endpoint||(protocol!=IPPROTO_TCP && protocol!=IPPROTO_UDP))return ERROR_INVALID_PARAMETER;
 FWPM_FILTER_CONDITION0 transport{};
 transport.fieldKey=FWPM_CONDITION_IP_PROTOCOL;
 transport.matchType=FWP_MATCH_EQUAL;
 transport.conditionValue.type=FWP_UINT8;
 transport.conditionValue.uint8=protocol;
 DWORD e=FwpmTransactionBegin0(engine,0);if(e)return e;
 FWPM_SUBLAYER0 sl{};sl.subLayerKey=sub;sl.displayData.name=subName;sl.flags=FWPM_SUBLAYER_FLAG_PERSISTENT;sl.weight=0x7f01;
 e=FwpmSubLayerAdd0(engine,&sl,nullptr);
 for(unsigned i=0;!e&&i<2;++i){
  const bool v6=i!=0;
  e=add(engine,i*4,v6,false,{});
  if(!e)e=add(engine,i*4+1,v6,true,{loopback()});
  if(!e&&endpointV6==v6)e=add(engine,i*4+2,v6,true,{app(appId),address(v6,endpoint6,endpoint4),port(endpoint),transport});
  if(!e&&tunLuid)e=add(engine,i*4+3,v6,true,{iface(*tunLuid)});
 }
 if(e){FwpmTransactionAbort0(engine);return e;}
 e=FwpmTransactionCommit0(engine);if(e)FwpmTransactionAbort0(engine);return e;
}
static DWORD inspect(HANDLE engine,int &count,unsigned *mask=nullptr){
 count=0;
 if(mask)*mask=0;
 for(unsigned i=0;i<8;++i){
  GUID key=ruleKey(i);FWPM_FILTER0 *f=nullptr;
  DWORD e=FwpmFilterGetByKey0(engine,&key,&f);
  if(e==FWP_E_FILTER_NOT_FOUND)continue;
  if(e)return e;
  bool valid=f&&IsEqualGUID(f->subLayerKey,sub)&&(f->flags&FWPM_FILTER_FLAG_PERSISTENT);
  FwpmFreeMemory0(reinterpret_cast<void**>(&f));if(!valid)return ERROR_INVALID_DATA;++count;
  if(mask)*mask|=1u<<i;
 }
 return ERROR_SUCCESS;
}
static DWORD clear(HANDLE engine){
 DWORD e=FwpmTransactionBegin0(engine,0);if(e)return e;
 int count=0;e=inspect(engine,count);
 for(unsigned i=0;!e&&i<8;++i){GUID key=ruleKey(i);e=FwpmFilterDeleteByKey0(engine,&key);if(e==FWP_E_FILTER_NOT_FOUND)e=0;}
 if(!e){e=FwpmSubLayerDeleteByKey0(engine,&sub);if(e==FWP_E_SUBLAYER_NOT_FOUND)e=0;}
 if(e){FwpmTransactionAbort0(engine);return e;}e=FwpmTransactionCommit0(engine);if(e)FwpmTransactionAbort0(engine);return e;
}
#ifndef NEXUS_GUARD
static DWORD armFixture(HANDLE engine){
 wchar_t path[32768]{};DWORD len=GetModuleFileNameW(nullptr,path,32768);if(!len||len>=32768)return ERROR_INVALID_NAME;
 FWP_BYTE_BLOB *appId=nullptr;DWORD e=FwpmGetAppIdFromFileName0(path,&appId);if(e)return e;
 e=FwpmTransactionBegin0(engine,0);
 if(!e){
  FWPM_SUBLAYER0 sl{};sl.subLayerKey=sub;sl.displayData.name=subName;sl.flags=FWPM_SUBLAYER_FLAG_PERSISTENT;sl.weight=0x7f01;
  e=FwpmSubLayerAdd0(engine,&sl,nullptr);
  FWP_BYTE_ARRAY16 ip6{};ip6.byteArray16[15]=1;
  for(unsigned i=0;!e&&i<2;++i){
   const bool v6=i!=0;
   auto remote=address(v6,ip6,0x7f000001);
   // Limit the deny-by-default model to two local fixture destinations.
   // No physical network route, DNS, DHCP or runner control traffic is touched.
   e=add(engine,i*4,v6,false,{remote,port(endpointPort)});
   if(!e)e=add(engine,i*4+1,v6,false,{remote,port(deniedPort)});
   if(!e)e=add(engine,i*4+2,v6,true,{app(appId),remote,port(endpointPort)});
  }
  if(e)FwpmTransactionAbort0(engine);
  else{e=FwpmTransactionCommit0(engine);if(e)FwpmTransactionAbort0(engine);}
 }
 FwpmFreeMemory0(reinterpret_cast<void**>(&appId));return e;
}
static int connectFixture(bool v6,bool denied){
 WSADATA w{};if(WSAStartup(MAKEWORD(2,2),&w))return 2;
 SOCKET s=socket(v6?AF_INET6:AF_INET,SOCK_STREAM,IPPROTO_TCP);
 if(s==INVALID_SOCKET){WSACleanup();return 2;}
 u_long nonblock=1;ioctlsocket(s,FIONBIO,&nonblock);
 int r;
 if(v6){sockaddr_in6 a{};a.sin6_family=AF_INET6;a.sin6_port=htons(denied?deniedPort:endpointPort);a.sin6_addr.u.Byte[15]=1;r=connect(s,reinterpret_cast<sockaddr*>(&a),sizeof(a));}
 else{sockaddr_in a{};a.sin_family=AF_INET;a.sin_port=htons(denied?deniedPort:endpointPort);a.sin_addr.s_addr=htonl(0x7f000001);r=connect(s,reinterpret_cast<sockaddr*>(&a),sizeof(a));}
 bool connected=r==0;
 if(r==SOCKET_ERROR&&WSAGetLastError()==WSAEWOULDBLOCK){
  fd_set writes,errors;FD_ZERO(&writes);FD_ZERO(&errors);FD_SET(s,&writes);FD_SET(s,&errors);timeval tv{2,0};
  if(select(0,nullptr,&writes,&errors,&tv)>0){int se=0,n=sizeof(se);connected=getsockopt(s,SOL_SOCKET,SO_ERROR,reinterpret_cast<char*>(&se),&n)==0&&se==0&&FD_ISSET(s,&writes);}
 }
 closesocket(s);WSACleanup();return connected?0:3;
}
}
int main(int argc,char **argv){
 using namespace nexus;
 if(argc==4&&std::strcmp(argv[1],"connect")==0){
  if((std::strcmp(argv[2],"4")&&std::strcmp(argv[2],"6"))||(std::strcmp(argv[3],"allow")&&std::strcmp(argv[3],"deny")))return 2;
  return connectFixture(std::strcmp(argv[2],"6")==0,std::strcmp(argv[3],"deny")==0);
 }
 if(argc!=2)return 2;
 bool arm=std::strcmp(argv[1],"arm-hold")==0,status=std::strcmp(argv[1],"status")==0,remove=std::strcmp(argv[1],"clear")==0;
 if(!arm&&!status&&!remove)return 2;
 HANDLE engine=nullptr;DWORD e=FwpmEngineOpen0(nullptr,RPC_C_AUTHN_WINNT,nullptr,nullptr,&engine);
 if(e){std::fprintf(stderr,"WFP open: %lu\n",e);return 1;}
 int count=0;
 if(arm){e=inspect(engine,count);if(!e&&count)e=ERROR_ALREADY_EXISTS;if(!e)e=armFixture(engine);}
 else if(remove)e=clear(engine);else e=inspect(engine,count);
 FwpmEngineClose0(engine);
 if(e){std::fprintf(stderr,"WFP policy error: %lu\n",e);return 1;}
 if(status){std::printf("%d\n",count);return count==6?0:count==0?3:4;}
 if(arm){std::puts("ARMED");std::fflush(stdout);Sleep(INFINITE);}
 return 0;
}
#else
// The service has already checked the core checksum and validated its config.
static DWORD arm(HANDLE engine,wchar_t **args){
 IN_ADDR v4{};
 FWP_BYTE_ARRAY16 v6{};
 bool ipv6=InetPtonW(AF_INET6,args[1],&v6)==1;
 if(!ipv6 && InetPtonW(AF_INET,args[1],&v4)!=1)return ERROR_INVALID_ADDRESS;
 wchar_t *end=nullptr;
 unsigned long portNumber=wcstoul(args[2],&end,10);
 if(*end || !portNumber || portNumber>65535)return ERROR_INVALID_PARAMETER;
 UINT8 protocol=wcscmp(args[3],L"tcp")==0?IPPROTO_TCP:wcscmp(args[3],L"udp")==0?IPPROTO_UDP:0;
 FWP_BYTE_BLOB *appId=nullptr;
 DWORD e=FwpmGetAppIdFromFileName0(args[0],&appId);
 if(e)return e;
 e=installProductionALE(engine,ipv6,v6,ntohl(v4.S_un.S_addr),static_cast<UINT16>(portNumber),protocol,appId,nullptr);
 FwpmFreeMemory0(reinterpret_cast<void**>(&appId));
 return e;
}
// Revoke both interface permits while preserving the original endpoint block.
static DWORD revokeTun(HANDLE engine){
 DWORD e=FwpmTransactionBegin0(engine,0);if(e)return e;
 int count=0;e=inspect(engine,count);
 for(unsigned i=3;!e && i<8;i+=4){
  GUID key=ruleKey(i);
  e=FwpmFilterDeleteByKey0(engine,&key);
  if(e==FWP_E_FILTER_NOT_FOUND)e=0;
 }
 if(e){FwpmTransactionAbort0(engine);return e;}
 return FwpmTransactionCommit0(engine);
}
// Require both deny filters, both loopback permits, exactly one endpoint
// permit, and neither of the two TUN permits.
static DWORD checkBase(HANDLE engine){
 DWORD e=FwpmTransactionBegin0(engine,FWPM_TXN_READ_ONLY);if(e)return e;
 int count=0;
 unsigned mask=0;
 e=inspect(engine,count,&mask);
 if(!e && mask!=0x37 && mask!=0x73)e=ERROR_INVALID_STATE;
 if(e){FwpmTransactionAbort0(engine);return e;}
 return FwpmTransactionCommit0(engine);
}
static DWORD bindTun(HANDLE engine){
 NET_LUID luid{};
 DWORD e=ConvertInterfaceAliasToLuid(L"NexusVPN",&luid);
 if(e)return e;
 e=FwpmTransactionBegin0(engine,0);if(e)return e;
 int count=0;e=inspect(engine,count);
 if(!e && count!=5)e=ERROR_INVALID_STATE;
 if(!e)e=add(engine,3,false,true,{iface(luid.Value)});
 if(!e)e=add(engine,7,true,true,{iface(luid.Value)});
 if(e){FwpmTransactionAbort0(engine);return e;}
 return FwpmTransactionCommit0(engine);
}
}
int wmain(int argc,wchar_t **argv){
 using namespace nexus;
 if(argc<2)return 2;
 HANDLE engine=nullptr;
 DWORD e=FwpmEngineOpen0(nullptr,RPC_C_AUTHN_WINNT,nullptr,nullptr,&engine);
 if(e)return 1;
 if(argc==6 && !wcscmp(argv[1],L"arm"))e=arm(engine,argv+2);
 else if(argc==2 && !wcscmp(argv[1],L"revoke-tun"))e=revokeTun(engine);
 else if(argc==2 && !wcscmp(argv[1],L"check-base"))e=checkBase(engine);
 else if(argc==2 && !wcscmp(argv[1],L"bind"))e=bindTun(engine);
 else if(argc==2 && !wcscmp(argv[1],L"status")){int count=0;e=inspect(engine,count);if(!e)std::printf("%d\n",count);}
 else if(argc==2 && !wcscmp(argv[1],L"clear"))e=clear(engine);
 else e=ERROR_INVALID_PARAMETER;
 FwpmEngineClose0(engine);
 if(e)std::fprintf(stderr,"WFP error %lu\n",e);
 return e?1:0;
}
#endif
