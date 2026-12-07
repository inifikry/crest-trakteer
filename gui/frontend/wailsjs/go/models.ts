export namespace main {
	
	export class Status {
	    version: string;
	    running: boolean;
	    status: string;
	    channelConfigured: boolean;
	    tokenConfigured: boolean;
	    crestNotifyFound: boolean;
	    configPath: string;
	    tipCount: number;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.running = source["running"];
	        this.status = source["status"];
	        this.channelConfigured = source["channelConfigured"];
	        this.tokenConfigured = source["tokenConfigured"];
	        this.crestNotifyFound = source["crestNotifyFound"];
	        this.configPath = source["configPath"];
	        this.tipCount = source["tipCount"];
	    }
	}

}

