// The only alternate deployment is the isolated visual preview.
export const publicPath = process.env.NEXT_PUBLIC_CLUSTERIUM_PREVIEW === "1" ? "/test" : "";
