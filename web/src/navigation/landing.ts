// 临时开关：只保留「循环控制台」一个功能入口。
//
// 哥哥 2026-11-24 的要求：左侧所有功能先下架，只留 /sapper。
// 这里刻意用「过滤」而不是删代码 —— 页面、路由、API 全部原样还在，
// 把 SAPPER_ONLY 改回 false 重新构建就全回来了（可逆，零迁移成本）。
export const SAPPER_ONLY = false;

/** 登录成功后、已登录访问登录页、点击 logo 时的落点。 */
export const LANDING_PATH = SAPPER_ONLY ? "/sapper" : "/function/tasks";
