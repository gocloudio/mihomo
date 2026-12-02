#import <NetworkExtension/NetworkExtension.h>
#import <bsm/libbsm.h>
#import <os/log.h>
#import <string.h>

@interface ProbeProvider : NETransparentProxyProvider
@property (atomic, copy) NSSet<NSString *> *pids;
@end

static os_log_t probeLog;

@implementation ProbeProvider

- (void)startProxyWithOptions:(NSDictionary<NSString *, id> *)options
            completionHandler:(void (^)(NSError *))completionHandler {
    NSString *pids = options[@"pids"];
    self.pids = [pids isKindOfClass:NSString.class]
        ? [NSSet setWithArray:[pids componentsSeparatedByString:@","]]
        : [NSSet set];

    NETransparentProxyNetworkSettings *settings =
        [[NETransparentProxyNetworkSettings alloc] initWithTunnelRemoteAddress:@"127.0.0.1"];
    NSMutableArray<NENetworkRule *> *rules = [NSMutableArray array];
    for (NSString *address in @[@"0.0.0.0", @"::"]) {
        nw_endpoint_t remote = nw_endpoint_create_host(address.UTF8String, "443");
        [rules addObject:[[NENetworkRule alloc] initWithRemoteNetworkEndpoint:remote
            remotePrefix:0 localNetworkEndpoint:nil localPrefix:0
            protocol:NENetworkRuleProtocolTCP direction:NETrafficDirectionOutbound]];
    }
    settings.includedNetworkRules = rules;
    unsigned long count = self.pids.count;
    [self setTunnelNetworkSettings:settings completionHandler:^(NSError *error) {
        if (error == nil) {
            os_log(probeLog, "probe ready; watching %{public}lu PID(s)", count);
        }
        completionHandler(error);
    }];
}

- (void)stopProxyWithReason:(NEProviderStopReason)reason completionHandler:(void (^)(void))completionHandler {
    self.pids = nil;
    completionHandler();
}

- (BOOL)handleNewFlow:(NEAppProxyFlow *)flow {
    NSData *data = flow.metaData.sourceAppAuditToken;
    audit_token_t token;
    if (data.length == sizeof(token)) {
        memcpy(&token, data.bytes, sizeof(token));
        pid_t pid = audit_token_to_pid(token);
        if ([self.pids containsObject:[NSString stringWithFormat:@"%d", pid]]) {
            os_log(probeLog, "observed PID %{public}d; passed through", pid);
        }
    }
    return NO;
}

@end

int main(void) {
    @autoreleasepool {
        probeLog = os_log_create("one.metacubex.mihomo.proxyprobe", "flows");
        [NEProvider startSystemExtensionMode];
        dispatch_main();
    }
}
