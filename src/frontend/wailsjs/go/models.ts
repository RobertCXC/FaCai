export namespace main {
	
	export class APIInfo {
	    baseUrl: string;
	    token: string;
	
	    static createFrom(source: any = {}) {
	        return new APIInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.baseUrl = source["baseUrl"];
	        this.token = source["token"];
	    }
	}

}

