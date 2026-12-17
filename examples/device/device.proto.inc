message DeviceInfo {
  int64 id = 1;
  string asset_code = 2;
  string name = 3;
  int64 dept_id = 4;
  int64 owner_id = 5;
  int64 version = 6;
}
message GetDeviceListRequest { Actor actor = 1; int64 page = 2; int64 page_size = 3; string keyword = 4; }
message GetDeviceListResponse { repeated DeviceInfo list = 1; int64 total = 2; }
message GetDeviceRequest { Actor actor = 1; int64 id = 2; }
message GetDeviceResponse { DeviceInfo device = 1; }
message CreateDeviceRequest { Actor actor = 1; string asset_code = 2; string name = 3; }
message UpdateDeviceRequest { Actor actor = 1; int64 id = 2; string name = 3; int64 version = 4; }
message DeleteDeviceRequest { Actor actor = 1; int64 id = 2; int64 version = 3; }
message ExportDevicesRequest { Actor actor = 1; string keyword = 2; }

service DeviceService {
  rpc GetDeviceList(GetDeviceListRequest) returns (GetDeviceListResponse);
  rpc GetDevice(GetDeviceRequest) returns (GetDeviceResponse);
  rpc CreateDevice(CreateDeviceRequest) returns (NoDataResponse);
  rpc UpdateDevice(UpdateDeviceRequest) returns (NoDataResponse);
  rpc DeleteDevice(DeleteDeviceRequest) returns (NoDataResponse);
  rpc ExportDevices(ExportDevicesRequest) returns (GetDeviceListResponse);
}
