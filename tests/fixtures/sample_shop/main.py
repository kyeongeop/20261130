from fastapi import FastAPI

from .orders import place_order

app = FastAPI()


class OrderController:
    def submit(self, item: str) -> dict:
        return place_order(item)


@app.post("/orders")
def create_order(item: str) -> dict:
    controller = OrderController()
    return controller.submit(item)


@app.get("/pipeline/{step}")
async def run_pipeline(step: str):
    # 动态属性查找，静态分析无法确定最终调用了哪个函数。
    handler = getattr(controller_holder, step)
    return handler()


class _ControllerHolder:
    def dynamic_route(self):
        from shadowpkg import dynamic

        dynamic.invoke()


controller_holder = _ControllerHolder()
